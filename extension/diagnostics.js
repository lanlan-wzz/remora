import { countEvent, startStream } from './sse.js'

let nextID = 1

function publicURL(raw) {
  if (!/^https?:\/\//i.test(raw)) return ''
  const url = new URL(raw)
  return (url.origin + url.pathname).slice(0, 500)
}

function addError(watch, kind, message, source, line, request) {
  const text = message.slice(0, 1000).replace(/https?:\/\/[^\s"'<>]+/g, url => url.split(/[?#]/)[0])
  watch.errors.push({ kind, message: text, source, line, request, time: Date.now() })
  if (watch.errors.length > 100) watch.errors.shift()
}

export function record(watch, event, p) {
  if (event === 'Runtime.consoleAPICalled') {
    // Runtime.enable may replay messages logged before watch start.
    if (p.timestamp < watch.since || !['warning', 'error', 'assert'].includes(p.type)) return
    const frame = p.stackTrace?.callFrames[0]
    const message = p.args.map(a => a.value ?? a.description ?? a.type).join(' ')
    addError(watch, p.type, message, publicURL(frame?.url), frame && frame.lineNumber + 1)
    return
  }
  if (event === 'Runtime.exceptionThrown') {
    if (p.timestamp < watch.since) return
    const e = p.exceptionDetails
    addError(watch, 'exception', e.exception?.description || e.text, publicURL(e.url), e.lineNumber + 1)
    return
  }
  const previous = watch.pending.get(p.requestId)
  if (event === 'Network.requestWillBeSent') {
    // CDP reuses the request ID across redirects. Each hop gets its own public ID.
    if (previous && p.redirectResponse) {
      previous.status = p.redirectResponse.status
      previous.state = 'redirect'
      previous.durationMs = Math.round((p.timestamp - previous.start) * 1000)
      watch.pending.delete(p.requestId)
    }
    const url = publicURL(p.request.url)
    if (!url) return
    const entry = {
      id: nextID++, url, method: p.request.method, type: p.type, state: 'pending',
      time: Math.round(p.wallTime * 1000), start: p.timestamp, requestId: p.requestId,
    }
    watch.requests.push(entry)
    // A long-running request still counts for wait --idle after leaving the list.
    if (watch.requests.length > 200) watch.requests.shift()
    watch.pending.set(p.requestId, entry)
    watch.changed = Date.now()
    return
  }
  if (!previous) return
  if (event === 'Network.responseReceived') {
    const response = p.response
    previous.status = response.status
    previous.mime = response.mimeType
    previous.details = {
      protocol: response.protocol,
      fromDiskCache: response.fromDiskCache,
      fromServiceWorker: response.fromServiceWorker,
      // responseReceived may reach the renderer after loadingFinished's timestamp.
      ttfbMs: response.timing?.receiveHeadersStart >= 0 ? Math.round(response.timing.receiveHeadersStart) : undefined,
    }
    previous.type = p.type
    if (watch.sse && response.mimeType === 'text/event-stream' && response.status < 400) {
      previous.stream = startStream(previous, watch.send)
    }
    if (response.status >= 400) {
      addError(watch, 'network', 'HTTP ' + response.status, previous.url, undefined, previous.id)
    }
  } else if (event === 'Network.eventSourceMessageReceived' && previous.sse && previous.type === 'EventSource') {
    countEvent(previous.sse, p.eventName, p.data)
  } else if (event === 'Network.dataReceived' && p.data) {
    previous.stream?.push(p.data)
  } else if (event === 'Network.loadingFinished' || event === 'Network.loadingFailed') {
    previous.durationMs = Math.round((p.timestamp - previous.start) * 1000)
    previous.bytes = p.encodedDataLength
    previous.state = p.canceled ? 'canceled' : p.errorText ? 'failed' : 'finished'
    previous.error = p.errorText
    previous.finished = previous.stream?.finish()
    watch.pending.delete(p.requestId)
    watch.changed = Date.now()
    if (previous.state === 'failed') addError(watch, 'network', p.errorText, previous.url, undefined, previous.id)
  }
}

export async function startWatch(session, sse) {
  if (session.watch) {
    if (sse) session.watch.sse = true
    return
  }
  const { send } = session
  const now = Date.now()
  session.watch = { since: now, changed: now, requests: [], errors: [], pending: new Map(), sse, send }
  try {
    await send('Network.enable', { maxTotalBufferSize: 4 << 20, maxResourceBufferSize: 1 << 20, maxPostDataSize: 0 })
    await send('Runtime.enable')
  } catch (error) {
    delete session.watch
    await send('Network.disable').catch(() => {})
    throw error
  }
}

function summary({ requestId, start, details, stream, finished, ...entry }) {
  return entry
}

export async function readWatch(send, watch, task, tab) {
  if (task.op === 'watch') {
    if (task.action === 'clear') {
      watch.since = watch.changed = Date.now()
      watch.requests.length = watch.errors.length = 0
      // In-flight requests still count towards wait --idle after clearing history.
    }
    return { watching: true, sse: watch.sse, since: watch.since, requests: watch.requests.length, errors: watch.errors.length }
  }
  if (task.id) {
    const entry = watch.requests.find(r => r.id === task.id)
    if (!entry) throw new Error('Request not found in this tab. Run remora network')
    await entry.finished
    const result = { request: { ...summary(entry), ...entry.details } }
    if (!task.body) return result
    if (entry.state !== 'finished') throw new Error('Only completed responses have a readable body')
    if (new URL(entry.url).origin !== new URL(tab.url).origin) throw new Error('Only same-origin response bodies are available')
    if (!/^(text\/|application\/.*(?:json|xml|javascript))/i.test(entry.mime)) {
      throw new Error('Only text responses are supported')
    }
    const { body, base64Encoded } = await send('Network.getResponseBody', { requestId: entry.requestId })
    if (base64Encoded) throw new Error('Binary response body is unavailable')
    const bytes = new TextEncoder().encode(body)
    result.truncated = bytes.length > task.maxBytes
    result.body = new TextDecoder().decode(bytes.subarray(0, task.maxBytes), { stream: result.truncated })
    return result
  }
  const filter = task.filter.toLowerCase()
  const errors = task.op === 'errors'
  const rows = errors ? watch.errors.filter(e => (e.message + ' ' + e.source).toLowerCase().includes(filter)) :
    watch.requests.filter(r => (!task.sse || r.sse) && (!task.failed || r.state === 'failed' || r.status >= 400) &&
      (!task.method || r.method.toUpperCase() === task.method) && (!task.status || r.status === task.status) &&
      (!task.type || r.type?.toUpperCase() === task.type) && r.url.toLowerCase().includes(filter))
  const recent = rows.slice(-task.limit).reverse()
  if (!errors) await Promise.all(recent.map(r => r.finished))
  return errors ? { errors: recent, total: rows.length } : { requests: recent.map(summary), total: rows.length }
}

// Runs in an isolated world of the main frame. Cookies stay in Chrome.
async function fetchPage({ op, url, method, json, maxBytes }) {
  const target = new URL(url, location.href)
  if (target.origin !== location.origin || !/^https?:$/.test(target.protocol) || target.username || target.password) {
    return { ok: false, error: 'Use a same-origin HTTP(S) URL without credentials' }
  }
  globalThis.remoraRequest = new AbortController()
  const { signal } = globalThis.remoraRequest
  try {
    const response = await fetch(target, {
      method, mode: 'same-origin', credentials: 'same-origin', redirect: 'error', signal,
      headers: json === undefined ? {} : { 'Content-Type': 'application/json' }, body: json,
    })
    const contentType = response.headers.get('content-type')?.split(';')[0] || ''
    const result = { ok: response.ok, status: response.status, contentType }
    if (!response.ok) result.error = 'HTTP ' + response.status
    if (op === 'download') {
      if (!response.ok) {
        response.body?.cancel()
        return result
      }
      if (!response.body) return { ...result, data: '' }
      const chunks = []
      const stream = response.body.getReader()
      for (;;) {
        const { done, value } = await stream.read()
        if (done) break
        maxBytes -= value.length
        if (maxBytes < 0) {
          stream.cancel()
          return { ok: false, error: 'Download exceeds 16 MiB' }
        }
        chunks.push(value)
      }
      const data = await new Promise((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(reader.result.split(',')[1])
        reader.onerror = () => reject(reader.error)
        reader.readAsDataURL(new Blob(chunks))
      })
      return { ...result, data }
    }
    if (!response.body) return result
    if (contentType && !/^(text\/|application\/.*(?:json|xml|javascript|x-www-form-urlencoded))/i.test(contentType)) {
      response.body.cancel()
      return { ...result, bodyOmitted: 'binary' }
    }
    const size = response.headers.get('content-length')
    if (size !== null && Number(size) <= maxBytes && !response.headers.has('content-encoding')) {
      return { ...result, body: await response.text(), truncated: false }
    }
    const reader = response.body.getReader()
    const decoder = new TextDecoder()
    let body = ''
    for (;;) {
      const { done, value } = await reader.read()
      if (done) return { ...result, body: body + decoder.decode(), truncated: false }
      body += decoder.decode(value.subarray(0, maxBytes), { stream: true })
      if (value.length > maxBytes) {
        reader.cancel()
        return { ...result, body, truncated: true }
      }
      maxBytes -= value.length
    }
  } catch {
    return { ok: false, error: signal.aborted ? 'Page request timed out' : 'Page request failed or redirected' }
  } finally {
    delete globalThis.remoraRequest
  }
}

export async function pageRequest(send, task) {
  const { frameTree } = await send('Page.getFrameTree')
  const { executionContextId } = await send('Page.createIsolatedWorld', {
    frameId: frameTree.frame.id, worldName: 'remora',
  })
  // Page timers are throttled in background tabs. Cancel from the extension.
  const timer = setTimeout(() => send('Runtime.evaluate', {
    contextId: executionContextId, expression: 'globalThis.remoraRequest?.abort()',
  }).catch(() => {}), task.timeout)
  try {
    const { result, exceptionDetails } = await send('Runtime.evaluate', {
      contextId: executionContextId, expression: '(' + fetchPage + ')(' + JSON.stringify(task) + ')',
      awaitPromise: true, returnByValue: true,
    })
    if (exceptionDetails) throw new Error('Unable to execute request. Check the URL and page state')
    return result.value
  } finally {
    clearTimeout(timer)
  }
}
