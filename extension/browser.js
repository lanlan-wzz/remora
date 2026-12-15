import { record, startWatch, readWatch, pageRequest } from './diagnostics.js'
import { frameList, selectFrame, inFrame, evaluate, performanceMetrics, problem, navigate } from './page.js'
import { control, snapshot, readContent } from './controls.js'
import { setRoute, clearRoute, routeStatus, handleRouteEvent } from './route.js'
import { inspectScripts, parsedScript } from './scripts.js'

async function press(send, key, keyCode, modifiers = 0) {
  const code = key.length === 1 ? 'Key' + key.toUpperCase() : key
  if (key.length === 1 && (modifiers & 8)) key = key.toUpperCase()
  const event = { key: key === 'Space' ? ' ' : key, code, modifiers, windowsVirtualKeyCode: keyCode }
  const text = modifiers & 7 ? undefined : key === 'Enter' ? '\r' : key === 'Space' ? ' ' : undefined
  await send('Input.dispatchKeyEvent', { type: 'keyDown', ...event, text })
  await send('Input.dispatchKeyEvent', { type: 'keyUp', ...event })
}

async function act(send, step, tabId, deadline, active) {
  const { op } = step
  if (op === 'snapshot') return snapshot(send, step, tabId)
  const resolve = () => control(send, step, tabId, deadline, active)
  if (op === 'text' || op === 'html') {
    if (step.target || step.ref) return resolve()
    const root = op === 'text' ? 'document.body' : 'document.documentElement'
    const args = JSON.stringify([op, step.offset ?? 0, step.limit ?? 4000])
    const { result, exceptionDetails } = await send('Runtime.evaluate', {
      expression: '(' + readContent + ').call(' + root + ', ...' + args + ')', returnByValue: true,
    })
    if (exceptionDetails) throw new Error(exceptionDetails.text)
    return result.value
  }
  if (op === 'wait') {
    const started = Date.now()
    const end = Math.min(deadline, started + (step.timeout ?? 10000))
    do {
      if (!active()) throw new Error('Disconnected')
      try {
        if (step.js) {
          const remaining = end - Date.now()
          if (remaining <= 0) break
          if (await evaluate(send, { expression: step.js, condition: true, timeout: remaining })) {
            return { waitedMs: Date.now() - started }
          }
        } else if (step.idle) {
          const watch = attached.get(tabId)?.watch
          if (!watch) throw new Error('Network watch ended')
          if (!watch.pending.size && Date.now() - Math.max(started, watch.changed) >= step.idle) return {}
        } else if (step.url) {
          const { frameTree } = await send('Page.getFrameTree')
          const url = frameTree.frame.url + (frameTree.frame.urlFragment || '')
          if (step.exact ? url === step.url : url.includes(step.url)) return {}
        } else if (step.text) {
          const expression = 'document.body?.innerText.includes(' + JSON.stringify(step.text) + ')'
          const { result, exceptionDetails } = await send('Runtime.evaluate', { expression, returnByValue: true })
          if (exceptionDetails) throw new Error(exceptionDetails.text)
          if (result.value) return {}
        } else if ((await resolve()).ready) return {}
      } catch (error) {
        if (step.js && (error.diagnostic?.code === 'JS_TIMEOUT' || /Execution was terminated|Script execution timed out/i.test(error.message))) break
        if (error.diagnostic?.code === 'JS_ERROR') throw error
        // Only an explicit read-only wait can resume across a frame navigation.
        if (error.diagnostic?.code !== 'FRAME_NOT_READY' &&
            !/Cannot find context|Execution context was destroyed/.test(error.message)) throw error
      }
      await new Promise(resolve => setTimeout(resolve, Math.min(150, end - Date.now())))
    } while (Date.now() < end)
    const reason = step.verify ? 'control state after click' : step.js ? 'JavaScript condition' : step.idle ? 'network idle' : step.url ? 'URL' : step.text ? 'text' : step.state || 'enabled control'
    throw problem('WAIT_TIMEOUT', 'Timed out waiting for ' + reason,
      'Check the current page before repeating any completed action.', { waitedMs: Date.now() - started })
  }
  if (op === 'screenshot') {
    const options = { format: 'png' }
    if (step.fullPage || step.target || step.ref) {
      const box = step.fullPage ? (await send('Page.getLayoutMetrics')).cssContentSize : await resolve()
      options.clip = { ...box, scale: 1 }
      options.captureBeyondViewport = true
    }
    // Windows Chrome can suspend painting hidden tabs. Keep the compositor
    // active only during capture, without switching tabs or resizing the page.
    const { result: { value: hidden } } = await send('Runtime.evaluate', { expression: 'document.hidden' })
    if (hidden) await send('Page.startScreencast', { maxWidth: 2, maxHeight: 2, everyNthFrame: 30 })
    let shot, timer
    try {
      shot = await Promise.race([
        send('Page.captureScreenshot', options),
        new Promise((_, reject) => {
          timer = setTimeout(() => reject(problem('SCREENSHOT_TIMEOUT', 'Chrome did not render the screenshot',
            'Make the tab visible and try again.')), 8000)
        }),
      ])
    } finally {
      clearTimeout(timer)
      if (hidden) await send('Page.stopScreencast').catch(() => {})
    }
    // Leave room for the JSON envelope under the relay's 32 MiB read limit.
    if (shot.data.length > (32 << 20) - 1024) {
      throw problem('SCREENSHOT_TOO_LARGE', 'PNG exceeds the relay limit', 'Capture a smaller element with --target.')
    }
    return shot
  }
  if (op === 'upload') return resolve()
  if (op === 'scroll') {
    // Mouse wheel events can stall indefinitely in a background tab.
    if (step.target || step.ref) return resolve()
    const by = JSON.stringify({ left: step.deltaX ?? 0, top: step.value, behavior: 'instant' })
    const { result, exceptionDetails } = await send('Runtime.evaluate', {
      expression: 'window.scrollBy(' + by + '); ({ scrollX, scrollY })', returnByValue: true,
    })
    if (exceptionDetails) throw new Error('Unable to scroll page')
    return result.value
  }
  const point = step.ref || step.target ? await resolve() : null
  if (!active()) throw new Error('Disconnected')
  if (point?.filled) return {}
  if (point?.changed === false) return point
  if (op === 'hover') {
    await send('Input.dispatchMouseEvent', { type: 'mouseMoved', ...point })
  } else if (['click', 'check', 'uncheck'].includes(op)) {
    const event = { ...point, button: 'left', clickCount: 1 }
    await send('Input.dispatchMouseEvent', { type: 'mousePressed', ...event })
    await send('Input.dispatchMouseEvent', { type: 'mouseReleased', ...event })
    if (op !== 'click') {
      // Verify without replaying the toggle.
      const state = await control(send, { ...step, op: 'checked', autoWait: 0 }, tabId, deadline, active)
      if (state.checked !== (op === 'check')) {
        throw problem('CHECK_FAILED', 'The control did not reach the requested state', 'Check the page before toggling again.')
      }
      return { changed: true, checked: state.checked }
    }
  } else if (op === 'fill') {
    if (step.value) await send('Input.insertText', { text: step.value })
    else await press(send, 'Backspace', 8)
  }
  if (op === 'press') await press(send, step.key, step.keyCode, step.modifiers)
  return {}
}

const busy = new Set()
const attached = new Map()
const detaching = new Map()
const scopes = new Map()
let keepAliveMs = 0
let attaches = 0
let reuses = 0

function availableSession(tabId, scope) {
  if (busy.has(tabId)) throw problem('TAB_BUSY', 'Tab is busy. Wait for the current command to finish',
    'Run commands on this tab sequentially, or combine steps with remora run --results.')
  const session = attached.get(tabId)
  if ((session?.watch || session?.route) && session.scope !== scope) {
    throw problem('SCOPE_CONFLICT', 'Another scope is using this tab',
      'Use a separate tab or finish watching and routing in the original scope.')
  }
  return session
}

function forget(tabId) {
  clearTimeout(attached.get(tabId)?.timer)
  clearTimeout(attached.get(tabId)?.route?.timer)
  attached.delete(tabId)
}

chrome.debugger.onDetach.addListener(({ tabId }) => forget(tabId))
chrome.debugger.onEvent.addListener(({ tabId }, method, params) => {
  const session = attached.get(tabId)
  if (!session) return
  if (method === 'Debugger.scriptParsed' && session.scripts) {
    parsedScript(session.scripts, params)
  } else if (method === 'Fetch.requestPaused' || method === 'Page.frameNavigated') {
    handleRouteEvent(session, method, params)
  } else if (method === 'Runtime.executionContextCreated') {
    const { id, auxData } = params.context
    if (auxData?.isDefault) session.contexts.set(auxData.frameId, id)
  } else if (method === 'Runtime.executionContextsCleared') {
    session.contexts.clear()
  } else if (method === 'Runtime.executionContextDestroyed') {
    for (const [frameId, id] of session.contexts) {
      if (id === params.executionContextId) session.contexts.delete(frameId)
    }
  } else if (session.watch) record(session.watch, method, params)
})
chrome.tabs.onRemoved.addListener(tabId => {
  forget(tabId)
  for (const [scope, bindings] of scopes) {
    for (const [name, id] of bindings) {
      if (id === tabId) bindings.delete(name)
    }
    if (!bindings.size) scopes.delete(scope)
  }
})

function detach(tabId) {
  if (detaching.has(tabId)) return detaching.get(tabId)
  if (!attached.has(tabId)) return
  forget(tabId)
  const pending = chrome.debugger.detach({ tabId }).catch(() => {}).finally(() => detaching.delete(tabId))
  detaching.set(tabId, pending)
  return pending
}

export async function disconnect() {
  scopes.clear()
  await Promise.all([...attached.keys()].map(detach))
}

function scheduleRelease(tabId, session) {
  clearTimeout(session.timer)
  if (keepAliveMs === -1) return
  const remaining = session.idleSince + keepAliveMs - Date.now()
  if (remaining <= 0) return detach(tabId)
  session.timer = setTimeout(() => detach(tabId), remaining)
}

export async function execute(task, active) {
  let tabId
  let completed = 0
  let current
  let verifying = false
  const results = task.results ? [] : undefined
  try {
    if (task.keepAliveMs !== undefined && task.keepAliveMs !== keepAliveMs) {
      keepAliveMs = task.keepAliveMs
      for (const [id, session] of attached) {
        if (!busy.has(id)) await scheduleRelease(id, session)
      }
    }
    if (task.op === 'debuggerStatus') {
      const watchingTabs = [...attached.keys()].filter(id => attached.get(id).watch)
      const routingTabs = [...attached.keys()].filter(id => attached.get(id).route)
      return { ok: true, debugger: { attachedTabs: [...attached.keys()], watchingTabs, routingTabs, attaches, reuses } }
    }
    const { scope } = task
    const bindings = scopes.get(scope)
    if (task.op === 'targets') {
      return { ok: true, scope, targets: Array.from(bindings ?? [], ([name, tab]) => ({ name, tab, attached: attached.has(tab) })) }
    }
    if (task.op === 'unbind') {
      const removed = bindings?.delete(task.name) ?? false
      if (!bindings?.size) scopes.delete(scope)
      return { ok: true, scope, removed }
    }
    if (task.binding) {
      const id = bindings?.get(task.binding)
      if (id === undefined) throw new Error('Unknown tab name. Run remora targets')
      if (task.tab !== undefined && task.tab !== id) throw new Error('Ref and name refer to different tabs')
      task.tab = id
    }
    if (task.op === 'detach') {
      const ids = [...attached.keys()].filter(id => task.tab === undefined ? attached.get(id).scope === scope : id === task.tab)
      for (const id of ids) availableSession(id, scope)
      await Promise.all(ids.map(detach))
      return { ok: true, detached: ids }
    }
    if (task.op === 'tabs') {
      const tabs = await chrome.tabs.query({ url: ['http://*/*', 'https://*/*'] })
      const filter = task.filter?.toLowerCase()
      const visible = tabs.map(({ id, active, title, url }) => ({
        id, active, title: title.slice(0, 100), url: url.split(/[?#]/)[0].slice(0, 200),
        names: Array.from(bindings ?? []).filter(([, tab]) => tab === id).map(([name]) => name),
        attached: attached.has(id), watching: !!attached.get(id)?.watch, routing: !!attached.get(id)?.route,
      }))
      return { ok: true, scope, tabs: visible.filter(t => !filter || t.title.toLowerCase().includes(filter) || t.url.toLowerCase().includes(filter)) }
    }
    let tab
    if (task.op === 'open') {
      tab = await chrome.tabs.create({ url: task.url, active: false })
      if (!task.actions?.length) return { ok: true, tab: tab.id }
    } else if (task.tab !== undefined) {
      tab = await chrome.tabs.get(task.tab)
    } else {
      tab = (await chrome.tabs.query({ active: true, lastFocusedWindow: true }))[0]
    }
    if (!tab) throw new Error('No active tab. Run remora tabs')
    tabId = tab.id
    // Chrome can expose the ID before the first HTTP document has committed.
    // Keep the original ID even if the user changes the active tab while loading.
    const started = Date.now()
    const first = task.actions?.[0]
    const readyBy = started + (task.timeout ?? (first?.op === 'wait' ? first.timeout : undefined) ?? 10000)
    while (tab.status === 'loading' && (!tab.url || tab.pendingUrl || tab.url === 'about:blank')) {
      if (!active()) throw new Error('Disconnected')
      if (Date.now() >= readyBy) throw problem('WAIT_TIMEOUT', 'Timed out waiting for page navigation',
        'Inspect the existing tab before navigating again.', { waitedMs: Date.now() - started })
      await new Promise(resolve => setTimeout(resolve, 75))
      tab = await chrome.tabs.get(tabId)
    }
    if (!/^https?:/.test(tab.url)) throw new Error('Select an HTTP(S) tab with --tab. Run remora tabs')
    if (task.op === 'bind') {
      const names = scopes.get(scope) ?? new Map()
      names.set(task.name, tabId)
      scopes.set(scope, names)
      return { ok: true, scope, name: task.name, tab: tabId }
    }
    let session = availableSession(tabId, scope)
    if (task.op === 'close') {
      await chrome.tabs.remove(tabId)
      return { ok: true, tab: tabId }
    }
    const routing = task.op === 'route'
    if (routing && task.action !== 'set' && !session?.route) return { ok: true, tab: tabId, routing: false }
    const watching = task.op === 'watch'
    const reading = task.op === 'network' || task.op === 'errors'
    if (watching && task.action === 'stop' && (!session?.route || !session.watch)) {
      if (session?.watch) await detach(tabId)
      return { ok: true, tab: tabId, watching: false }
    }
    if (watching && task.action === 'status' && !session?.watch) {
      return { ok: true, tab: tabId, watching: false }
    }
    if ((watching && task.action === 'start' || routing && task.action === 'set') && keepAliveMs === 0) {
      throw new Error('Recording and routing need a retained debugger. Run remora config --keep-alive 2m')
    }
    if (!session?.watch && (reading || (watching && task.action === 'clear') || task.actions?.some(s => s.idle))) {
      throw new Error('Not recording this tab. Run remora watch start --tab ID first')
    }
    busy.add(tabId)
    const target = { tabId }
    let resolvedNodes = false
    const send = (method, params = {}) => {
      if (params.objectGroup) resolvedNodes = true
      return chrome.debugger.sendCommand(target, method, params)
    }
    let emulateFocus = false
    let temporaryRuntime = false
    try {
      if (session) {
        clearTimeout(session.timer)
        reuses++
      } else {
        if (detaching.has(tabId)) await detaching.get(tabId)
        await chrome.debugger.attach(target, '1.3')
        session = { contexts: new Map(), send: (method, params) => chrome.debugger.sendCommand(target, method, params) }
        attached.set(tabId, session)
        attaches++
      }
      session.scope = scope
      const deadline = started + (task.budgetMs ?? 50000)
      const result = { ok: true, tab: tabId }
      if (routing) {
        if (task.action === 'set') await setRoute(session, task)
        if (task.action === 'clear') await clearRoute(session)
        return { ...result, ...routeStatus(session.route) }
      }
      if (watching || reading) {
        if (task.action === 'stop') {
          await send('Network.disable')
          await send('Runtime.disable')
          session.contexts.clear()
          delete session.watch
          return { ...result, watching: false }
        }
        if (task.action === 'start') await startWatch(session, task.sse)
        return { ...result, ...await readWatch(send, session.watch, task, tab) }
      }
      if (['goto', 'reload', 'back', 'forward'].includes(task.op)) {
        current = task.op
        let timeout
        try {
          // Page.navigate can block on the first byte. Never replay a timed-out navigation.
          result.url = await Promise.race([
            navigate(send, task, tabId, readyBy, active),
            new Promise((_, reject) => {
              timeout = setTimeout(() => reject(problem('WAIT_TIMEOUT', 'Timed out waiting for navigation',
                'Navigation may still complete. Inspect the tab before retrying.')), readyBy - Date.now())
            }),
          ])
        } finally {
          clearTimeout(timeout)
        }
        completed++
        if (!task.actions?.length) return { ...result, completed }
      }
      if (task.op === 'request' || task.op === 'download') return { ...result, ...await pageRequest(send, task) }
      if (task.op === 'frames') return { ...result, frames: await frameList(send) }
      if (task.op === 'perf') return { ...result, metrics: await performanceMetrics(send) }
      if (['scripts', 'source', 'search'].includes(task.op)) {
        return { ...result, ...await inspectScripts(session, task, deadline, active) }
      }
      let page = send
      const document = task.actions?.find(step => step.ref)?.ref.document
      if (task.frame || document) {
        const frameId = await selectFrame(send, task.frame, document)
        if (frameId) {
          if (task.actions?.some(s => s.op === 'press' && !s.ref && !s.target)) {
            throw new Error('Give press an explicit control in the selected frame')
          }
          if (!session.watch) {
            await send('Runtime.enable')
            temporaryRuntime = true
          }
          page = inFrame(send, frameId, session.contexts)
          result.frame = frameId
        }
      }
      if (task.op === 'eval') return { ...result, ...await evaluate(page, task) }
      // A hidden Windows Chrome tab can acknowledge input without delivering it.
      // Emulate focus only for this command. Never activate a tab or replay clicks.
      if (task.actions.some(s => ['click', 'check', 'uncheck', 'hover', 'focus', 'press', 'fill', 'select'].includes(s.op))) {
        const win = tab.active && await chrome.windows.get(tab.windowId)
        emulateFocus = !win || !win.focused || win.state === 'minimized'
        if (emulateFocus) await send('Emulation.setFocusEmulationEnabled', { enabled: true })
      }
      for (const step of task.actions) {
        current = step.op
        if (!active() || Date.now() >= deadline) throw new Error('Stopped before next step')
        const end = step === first && step.op === 'wait' ? readyBy : deadline
        const output = await act(page, step, tabId, end, active)
        if (step.verify && output.changed !== false) {
          // A ref must stay on its original node. Only a locator may match a replacement.
          verifying = true
          const { target, ref, within, verify, timeout } = step
          await act(page, { op: 'wait', target, ref, within, verify, timeout }, tabId, deadline, active)
          verifying = false
          Object.assign(output, { changed: true, verified: true })
        }
        if (results) {
          results.push({ op: step.op, ...output })
        } else {
          if (step.op === 'snapshot') {
            delete result.refPrefix
            delete result.contexts
          }
          if (step.verify || (result.verified && ['click', 'check', 'uncheck'].includes(step.op))) {
            delete result.verified
            delete result.changed
            delete result.checked
          }
          Object.assign(result, output)
        }
        completed++
      }
      return { ...result, completed, results }
    } finally {
      if (session && attached.get(tabId) === session) {
        if (!active() || keepAliveMs === 0) {
          await detach(tabId)
        } else {
          if (emulateFocus) await send('Emulation.setFocusEmulationEnabled', { enabled: false }).catch(() => {})
          if (temporaryRuntime) {
            await send('Runtime.disable').catch(() => {})
            session.contexts.clear()
          }
          // Retained CDP connections must not keep DOM nodes from earlier actions alive.
          if (resolvedNodes) await send('Runtime.releaseObjectGroup', { objectGroup: 'remora' }).catch(() => {})
          session.idleSince = Date.now()
          await scheduleRelease(tabId, session)
        }
      }
      busy.delete(tabId)
    }
  } catch (error) {
    return { ok: false, tab: tabId, completed, results, failedStep: current ? completed + 1 : undefined,
      action: current, error: error.message, ...error.diagnostic,
      ...(verifying && { phase: 'verify', inputSent: true,
        hint: 'Click sent. Take a fresh snapshot and check the same record before retrying.' }) }
  }
}
