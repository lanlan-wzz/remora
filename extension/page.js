export function problem(code, message, hint, details = {}) {
  return Object.assign(new Error(message), { diagnostic: { code, hint, ...details } })
}

export async function navigate(send, task, tabId, deadline, active) {
  const before = (await send('Page.getFrameTree')).frameTree.frame
  const ensureActive = () => {
    if (!active()) throw new Error('Disconnected')
    if (Date.now() >= deadline) throw problem('WAIT_TIMEOUT', 'Timed out waiting for navigation',
      'Check the current page before navigating again.')
  }
  ensureActive()
  let entry, sameDocument
  if (task.op === 'goto') {
    const response = await send('Page.navigate', { url: task.url })
    if (response.errorText || response.isDownload) throw new Error(response.errorText || 'Navigation started a download')
    sameDocument = !response.loaderId
  } else if (task.op === 'reload') {
    await send('Page.reload')
  } else {
    const { entries, currentIndex } = await send('Page.getNavigationHistory')
    entry = entries[currentIndex + (task.op === 'back' ? -1 : 1)]
    if (!entry || !/^https?:/.test(entry.url)) throw new Error('No HTTP(S) history entry in that direction')
    ensureActive()
    await send('Page.navigateToHistoryEntry', { entryId: entry.id })
  }
  for (;;) {
    ensureActive()
    const frame = (await send('Page.getFrameTree')).frameTree.frame
    let committed = sameDocument || frame.loaderId !== before.loaderId
    if (entry && !committed) {
      const { entries, currentIndex } = await send('Page.getNavigationHistory')
      committed = entries[currentIndex]?.id === entry.id
    }
    if (committed && (await chrome.tabs.get(tabId)).status === 'complete') {
      if (!/^https?:/.test(frame.url)) throw new Error('The destination is not an HTTP(S) page')
      return frame.url.split(/[?#]/)[0].slice(0, 200)
    }
    await new Promise(resolve => setTimeout(resolve, 50))
  }
}

function flatten(tree) {
  return [tree.frame, ...(tree.childFrames || []).flatMap(flatten)]
}

export async function frameList(send) {
  const { frameTree } = await send('Page.getFrameTree')
  return flatten(frameTree).map(({ id, parentId, name, url, securityOrigin }) => ({
    id, parentId, name: name || '', url: url.split(/[?#]/)[0].slice(0, 200),
    sameOrigin: securityOrigin === frameTree.frame.securityOrigin,
  }))
}

// Bind the entire batch before any action, even when only its last step has a ref.
export async function selectFrame(send, name, document) {
  const { frameTree } = await send('Page.getFrameTree')
  const frames = flatten(frameTree)
  let matches = name ? frames.filter(f => f.id === name) : frames.filter(f => f.loaderId.startsWith(document))
  if (name && !matches.length) matches = frames.filter(f => f.name === name)
  if (matches.length !== 1) {
    if (!name) throw problem('STALE_REF', 'Page changed. Take a new snapshot', 'Use a fresh ref from this tab.')
    throw problem('FRAME_MATCH', 'Matched ' + matches.length + ' frames. Use an ID from remora frames',
      'List the frames and select one by ID.', { matches: matches.length })
  }
  const frame = matches[0]
  if (document && !frame.loaderId.startsWith(document)) throw new Error('Frame and ref belong to different documents')
  if (frame.securityOrigin !== frameTree.frame.securityOrigin) throw new Error('Only same-origin frames are supported')
  return frame.id === frameTree.frame.id ? undefined : frame.id
}

export function inFrame(send, frameId, contexts) {
  let verified
  return async (method, params = {}) => {
    const scoped = ['Runtime.evaluate', 'DOM.resolveNode', 'Accessibility.getFullAXTree'].includes(method)
    if (scoped) {
      for (let i = 0; !contexts.has(frameId) && i < 10; i++) {
        await new Promise(resolve => setTimeout(resolve, 20))
      }
      if (!contexts.has(frameId)) throw problem('FRAME_NOT_READY', 'Frame is not ready', 'Check remora frames for the current frame ID.')
    }
    const contextId = contexts.get(frameId)
    if (method === 'Page.getFrameTree' || (scoped && contextId !== verified)) {
      const { frameTree } = await send('Page.getFrameTree')
      const frame = flatten(frameTree).find(f => f.id === frameId)
      if (!frame) throw new Error('Frame was removed. Run remora frames again')
      if (frame.securityOrigin !== frameTree.frame.securityOrigin) throw new Error('Only same-origin frames are supported')
      if (method === 'Page.getFrameTree') return { frameTree: { frame } }
      verified = contextId
    }
    if (method === 'Runtime.evaluate') params.contextId = contextId
    if (method === 'DOM.resolveNode') params.executionContextId = contextId
    if (method === 'Accessibility.getFullAXTree') params.frameId = frameId
    return send(method, params)
  }
}

// Bound the serialized result before it crosses the debugger connection.
function encodeResult(value, maxBytes) {
  if (value === undefined) return { type: 'undefined', value: null }
  const json = JSON.stringify(value, (_, v) => typeof v === 'bigint' ? String(v) : v)
  if (json === undefined) throw new Error('Return a JSON-serializable value')
  const bytes = new TextEncoder().encode(json)
  if (bytes.length > maxBytes) {
    return { truncated: true, bytes: bytes.length,
      preview: new TextDecoder().decode(bytes.subarray(0, maxBytes), { stream: true }) }
  }
  return { value: JSON.parse(json), truncated: false }
}

export async function evaluate(send, task) {
  const code = task.expression.trim().replace(/;$/, '')
  const expression = task.condition
    ? '(async () => !!(await (\n' + code + '\n)))()'
    : '(async () => (' + encodeResult + ')(await (\n' + code + '\n), ' + task.maxBytes + '))()'
  let timer
  try {
    // CDP timeout covers synchronous evaluation. A pending Promise also needs a wall clock limit.
    const { result, exceptionDetails } = await Promise.race([
      send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, timeout: task.timeout }),
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(problem('JS_TIMEOUT', 'JavaScript timed out. Pending page work may still finish',
          'Check the page before trying again.')), task.timeout)
      }),
    ])
    if (exceptionDetails) {
      const message = exceptionDetails.exception?.description || exceptionDetails.text
      throw problem('JS_ERROR', message.split('\n')[0].slice(0, 500), 'Check the expression and current page.')
    }
    return result.value
  } finally {
    clearTimeout(timer)
  }
}

function pageMetrics() {
  const nav = performance.getEntriesByType('navigation')[0]
  const paints = performance.getEntriesByType('paint')
  const resources = performance.getEntriesByType('resource')
  const ms = n => n > 0 ? Math.round(n * 10) / 10 : null
  const read = type => {
    if (!PerformanceObserver.supportedEntryTypes.includes(type)) return []
    const observer = new PerformanceObserver(() => {})
    observer.observe({ type, buffered: true })
    const records = observer.takeRecords()
    observer.disconnect()
    return records
  }
  const shifts = read('layout-shift').filter(e => !e.hadRecentInput)
  let first = 0, last = 0, sum = 0, cls = 0
  for (const entry of shifts) {
    if (!sum || entry.startTime - last >= 1000 || entry.startTime - first >= 5000) {
      first = entry.startTime
      sum = 0
    }
    last = entry.startTime
    sum += entry.value
    cls = Math.max(cls, sum)
  }
  const tasks = read('longtask')
  return {
    visibility: document.visibilityState,
    initialVisibility: performance.getEntriesByType('visibility-state')[0]?.name ?? null,
    ttfbMs: ms(nav?.responseStart), domContentLoadedMs: ms(nav?.domContentLoadedEventEnd),
    loadMs: ms(nav?.loadEventEnd), fcpMs: ms(paints.find(e => e.name === 'first-contentful-paint')?.startTime),
    lcpMs: ms(read('largest-contentful-paint').at(-1)?.startTime),
    cls: Math.round(cls * 10000) / 10000, longTasks: tasks.length,
    longTaskMs: Math.round(tasks.reduce((n, e) => n + e.duration, 0)),
    resources: resources.length, resourceTransferBytes: resources.reduce((n, e) => n + e.transferSize, 0),
  }
}

export async function performanceMetrics(send) {
  const { result, exceptionDetails } = await send('Runtime.evaluate', {
    expression: '(' + pageMetrics + ')()', returnByValue: true,
  })
  if (exceptionDetails) throw new Error('Unable to read browser performance entries')
  await send('Performance.enable')
  try {
    const { metrics } = await send('Performance.getMetrics')
    const values = Object.fromEntries(metrics.map(m => [m.name, m.value]))
    return { ...result.value, nodes: values.Nodes, jsHeapUsedBytes: values.JSHeapUsedSize,
      jsHeapTotalBytes: values.JSHeapTotalSize }
  } finally {
    await send('Performance.disable')
  }
}
