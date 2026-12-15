import { problem } from './page.js'

const interactive = new Set([
  'button', 'link', 'textbox', 'searchbox', 'combobox', 'checkbox', 'radio', 'switch',
  'option', 'menuitem', 'tab', 'treeitem', 'slider', 'spinbutton', 'listbox', 'togglebutton',
  'menuitemcheckbox', 'menuitemradio',
])

async function elements(send, objectId) {
  let within, nodes
  if (objectId) {
    // queryAXTree can wait indefinitely for a render in a background tab.
    const { node } = await send('DOM.describeNode', { objectId, depth: -1, pierce: true })
    within = new Map()
    const queue = [node]
    for (const item of queue) {
      if (item.nodeType === 1) within.set(item.backendNodeId, within.size)
      if (item.children) queue.push(...item.children)
      if (item.shadowRoots) queue.push(...item.shadowRoots)
    }
    // Avoid transferring the whole page for a small dialog. Bound the CDP fan-out.
    if (within.size <= 64) {
      const parts = await Promise.all(Array.from(within.keys(), async backendNodeId => {
        try {
          const part = await send('Accessibility.getPartialAXTree', { backendNodeId, fetchRelatives: false })
          return part.nodes.find(n => n.backendDOMNodeId === backendNodeId && !n.ignored)
        } catch (error) {
          // A descendant can disappear between describeNode and the AX query.
          if (!/No node found for given backend id|No node with given id found/i.test(error.message)) throw error
        }
      }))
      nodes = parts.filter(Boolean)
    }
  }
  nodes ??= (await send('Accessibility.getFullAXTree')).nodes
  const controls = nodes.filter(n => !n.ignored && n.backendDOMNodeId && interactive.has(n.role.value) &&
    (!within || within.has(n.backendDOMNodeId)))
    .map(n => ({
      node: n.backendDOMNodeId, role: n.role.value, name: n.name?.value || '',
      ...Object.fromEntries((n.properties || [])
        .filter(p => ['disabled', 'checked', 'selected', 'expanded', 'pressed'].includes(p.name))
        .map(p => [p.name, p.value.value])),
    }))
  // Keep scoped pagination in the same order when Chrome inserts implicit AX nodes (e.g. select).
  if (within) controls.sort((a, b) => within.get(a.node) - within.get(b.node))
  return controls
}

async function pageInfo(send) {
  const { frameTree } = await send('Page.getFrameTree')
  const { loaderId, url } = frameTree.frame
  return { doc: loaderId.slice(0, 10), url: url.split(/[?#]/)[0].slice(0, 200) }
}

function describe({ node, name, ...item }, prefix) {
  return { ref: prefix + node, ...item, name: name.slice(0, 120) }
}

// Runs once in the page with the actual AX nodes, never a second list joined by position.
function snapshotDetails(selector, attrs, ...controls) {
  if (selector && !controls.length) this.querySelector(selector)
  const rows = new Map()
  const contexts = []
  const details = controls.map(control => {
    const item = {}
    if (!control?.isConnected) return item
    if (attrs) {
      for (const key of ['class', 'title', 'aria-pressed', 'data-testid']) {
        const value = control.getAttribute(key)
        if (value) (item.attrs ??= {})[key] = value.slice(0, 120)
      }
    }
    const row = selector && control.closest(selector)
    if (!row) return item
    if (rows.has(row)) return { ...item, ctx: rows.get(row) }
    let ancestor = row
    while (ancestor && !this.contains(ancestor)) ancestor = ancestor.getRootNode().host
    if (!ancestor) return item
    item.ctx = contexts.length
    rows.set(row, item.ctx)
    const info = {}
    for (const key of ['id', 'data-id', 'data-key', 'data-row-key']) {
      const value = row.getAttribute(key)
      if (value && value.length <= 100) info[key] = value
    }
    if (!row.matches('textarea, [contenteditable]') && !row.querySelector('textarea, [contenteditable]')) {
      info.text = (row.innerText || '').replace(/\s+/g, ' ').trim().slice(0, 80)
    }
    const links = new Set()
    for (const link of row.querySelectorAll('a[href]')) {
      if (link.protocol === 'https:' || link.protocol === 'http:') links.add((link.origin + link.pathname).slice(0, 200))
      if (links.size === 3) break
    }
    if (links.size) info.links = [...links]
    contexts.push(info)
    return item
  })
  return { details, contexts }
}

export async function snapshot(send, step, tabId) {
  const { doc, url } = await pageInfo(send)
  const refPrefix = '@' + tabId + '.' + doc + '.'
  const offset = step.offset ?? 0
  const filter = step.filter?.toLowerCase()
  let objectId
  if (step.within) {
    const target = step.within.startsWith('css=') ? step.within : 'css=' + step.within
    const root = await locate(send, { target })
    if (!root.objectId) throw problem(root.matches ? 'AMBIGUOUS' : 'NOT_FOUND', 'Matched ' + root.matches + ' containers',
      'Choose a unique container with --within.', { matches: root.matches })
    objectId = root.objectId
  }
  const items = (await elements(send, objectId)).filter(el => !filter ||
    el.name.toLowerCase().includes(filter) || el.role.toLowerCase().includes(filter))
  const page = items.slice(offset, offset + (step.limit ?? 40))
  const next = offset + page.length
  const meta = { url, total: items.length, offset, nextOffset: next < items.length ? next : null }
  if (step.context || step.attrs) {
    const scope = objectId || (await send('Runtime.evaluate', { expression: 'document', objectGroup: 'remora' })).result.objectId
    const nodes = await Promise.all(page.map(el => resolveNode(send, el.node)))
    const { result, exceptionDetails } = await send('Runtime.callFunctionOn', {
      objectId: scope, functionDeclaration: snapshotDetails.toString(), returnByValue: true,
      arguments: [{ value: step.context }, { value: step.attrs },
        ...nodes.map(node => node ? { objectId: node.objectId } : { value: null })],
    })
    if (exceptionDetails) throw problem('INVALID_SELECTOR', 'Invalid row context selector', 'Use a CSS selector such as article or tr.')
    const { details, contexts } = result.value
    if (step.sharedContext) meta.contexts = contexts
    for (const [i, { attrs, ctx }] of details.entries()) {
      if (attrs) page[i].attrs = attrs
      if (ctx === undefined) continue
      if (step.sharedContext) page[i].ctx = ctx
      else page[i].context = contexts[ctx]
    }
  }
  if (!step.compact) return { ...meta, controls: page.map(el => describe(el, refPrefix)) }
  const controls = page.map(({ node, role, name, ...states }) => {
    const row = [node, role, name.slice(0, 120)]
    if (Object.keys(states).length) row.push(states)
    return row
  })
  return { ...meta, refPrefix, controls }
}

// Runs in the page. A numeric result reports the match count without copying the DOM.
function findElement(kind, value) {
  const matches = new Set()
  const roots = [document]
  const initial = Array.from(value.trim())[0]?.toLowerCase()
  for (const root of roots) {
    const nodes = root.querySelectorAll('*')
    if (kind === 'css') {
      for (const el of root.querySelectorAll(value)) matches.add(el)
    }
    for (const el of nodes) {
      if (el.shadowRoot) roots.push(el.shadowRoot)
      if (kind === 'testid' && el.getAttribute('data-testid') === value) matches.add(el)
      if (kind === 'placeholder' && el.getAttribute('placeholder') === value) matches.add(el)
      if (kind === 'label') {
        if (el.getAttribute('aria-label') === value) matches.add(el)
        if (el.localName === 'label' && el.control) {
          let text = el.innerText
          if (el.contains(el.control) && el.control.localName === 'select') {
            const copy = el.cloneNode(true)
            copy.querySelector('select').remove()
            text = copy.textContent
          }
          if (text.trim() === value) matches.add(el.control)
        }
      }
      // A cheap prefilter must still allow collapsed whitespace and nested markup.
      if (kind === 'text' && el.textContent?.toLowerCase().includes(initial) &&
          el.innerText?.trim() === value && el.getClientRects().length) {
        // Prefer the innermost match when a container repeats its child's text.
        for (let parent = el.parentElement; parent; parent = parent.parentElement) matches.delete(parent)
        matches.add(el)
      }
    }
  }
  return matches.size === 1 ? matches.values().next().value : matches.size
}

async function locate(send, step) {
  let backendNodeId
  if (step.ref) {
    if (step.ref.document !== (await pageInfo(send)).doc) {
      throw problem('STALE_REF', 'Page changed. Take a new snapshot', 'Use a fresh ref from this tab.')
    }
    backendNodeId = step.ref.node
  } else {
    const dom = /^(css|testid|placeholder|label|text)=(.*)$/s.exec(step.target)
    if (dom) {
      if (!dom[2] || (dom[1] === 'text' && !dom[2].trim())) {
        throw problem('INVALID_SELECTOR', 'Empty DOM locator', 'Provide a value after the equals sign.')
      }
      const { result, exceptionDetails } = await send('Runtime.evaluate', {
        expression: '(' + findElement + ')(...' + JSON.stringify(dom.slice(1)) + ')', objectGroup: 'remora',
      })
      if (exceptionDetails) throw problem('INVALID_SELECTOR', 'Invalid DOM locator. Check the selector', 'Check CSS syntax or use a snapshot ref.')
      return result.objectId ? { objectId: result.objectId } : { matches: result.value }
    }
    const role = /^role=([^:]+):(.*)$/s.exec(step.target)
    const name = role ? role[2] : step.target.replace(/^name=/, '')
    const items = await elements(send)
    const matches = items.filter(el => el.name === name && (!role || role[1] === el.role))
    if (matches.length !== 1) {
      const needle = name.toLowerCase()
      const related = matches.length ? matches : items.filter(el => needle && el.name.toLowerCase().includes(needle))
      return { matches: matches.length, related: related.slice(0, 5) }
    }
    backendNodeId = matches[0].node
  }
  const node = await resolveNode(send, backendNodeId)
  if (node) return node
  if (!step.ref || (step.op === 'wait' && ['hidden', 'detached'].includes(step.state))) return { matches: 0 }
  throw problem('STALE_REF', 'Control was removed', 'Take a new snapshot and choose the current control.')
}

async function resolveNode(send, backendNodeId) {
  try {
    const { object } = await send('DOM.resolveNode', { backendNodeId, objectGroup: 'remora' })
    return object
  } catch (error) {
    if (!/No node found for given backend id|No node with given id found/i.test(error.message)) throw error
  }
}

export function readContent(op, offset = 0, limit = 4000) {
  const text = (op === 'html' ? this.outerHTML : this.innerText) || ''
  const end = offset + limit
  // Offsets count code points. Only surrogate pairs shift the UTF-16 slice boundaries.
  let from = offset, to = end, length = text.length
  const pairs = /[\uD800-\uDBFF][\uDC00-\uDFFF]/g
  while (pairs.test(text)) {
    const index = pairs.lastIndex - 2
    if (index < from) from++
    if (index < to) to++
    length--
  }
  return { [op]: text.slice(from, to), [op + 'Length']: length, [op + 'Offset']: offset,
    [op === 'text' ? 'nextTextOffset' : 'nextHtmlOffset']: end < length ? end : null }
}

// Runs on a resolved DOM node. No selector or user text is interpolated into JavaScript.
function prepareControl(op, choice, verify, ref, within) {
  if (verify) {
    if (ref && !this.isConnected) return { blocked: 'DETACHED' }
    if (within && !this.closest(within)) return { blocked: 'ROW_CHANGED' }
    const matched = this.isConnected && this.matches(verify)
    if (op === 'wait') return { ready: matched }
    if (matched) return { changed: false, verified: true }
  }
  if (op === 'wait') {
    if (choice === 'attached') return { ready: this.isConnected }
    if (choice === 'detached') return { ready: !this.isConnected }
    const visible = this.isConnected && this.getClientRects().length > 0 &&
      this.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })
    if (choice === 'hidden') return { ready: !visible }
    return { ready: visible && (choice === 'visible' || !this.matches(':disabled,[aria-disabled=true]')) }
  }
  if (!this.isConnected) return { blocked: 'DETACHED' }
  if (op === 'check' || op === 'uncheck' || op === 'checked') {
    let checked
    if (this.matches('input[type=checkbox]')) {
      checked = this.indeterminate ? 'mixed' : this.checked
    } else if (this.matches('[role=checkbox],[role=switch],[role=menuitemcheckbox]')) {
      const aria = this.getAttribute('aria-checked')
      if (!['true', 'false', 'mixed'].includes(aria)) return { error: 'Expected an aria-checked state' }
      checked = aria === 'mixed' ? aria : aria === 'true'
    } else return { error: 'Expected a checkbox or switch' }
    if (op === 'checked' || checked === (op === 'check')) return { checked, changed: false }
  }
  if (op !== 'screenshot' && this.matches(':disabled,[aria-disabled=true]')) return { blocked: 'DISABLED' }
  if (op === 'upload') {
    if (!this.matches('input[type=file]')) return { error: 'Expected an input[type=file]' }
    if (!this.multiple && choice.length > 1) return { error: 'File input does not support multiple files' }
    const transfer = new DataTransfer()
    for (const file of choice) {
      let bytes
      if (Uint8Array.fromBase64) {
        bytes = Uint8Array.fromBase64(file.data)
      } else {
        const raw = atob(file.data)
        bytes = new Uint8Array(raw.length)
        for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i)
      }
      transfer.items.add(new File([bytes], file.name, { type: file.type, lastModified: file.modified }))
    }
    this.files = transfer.files
    this.dispatchEvent(new Event('input', { bubbles: true, composed: true }))
    this.dispatchEvent(new Event('change', { bubbles: true }))
    return { files: Array.from(transfer.files, f => ({ name: f.name, bytes: f.size })) }
  }
  if (op === 'scroll') {
    this.scrollBy({ ...choice, behavior: 'instant' })
    return { scrollX: this.scrollLeft, scrollY: this.scrollTop }
  }
  if (!this.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true }) || !this.getClientRects().length) {
    return { blocked: 'HIDDEN' }
  }
  const frames = []
  for (let view = this.ownerDocument.defaultView; view !== view.top; view = view.parent) {
    const frame = view.frameElement
    if (!frame) return { error: 'Only same-origin frames are supported' }
    if (!frame.offsetWidth || !frame.offsetHeight) return { blocked: 'HIDDEN' }
    frames.push(frame)
  }
  if (op === 'screenshot') {
    // CDP clips in top-level document coordinates. Do not scroll or focus the page.
    let { left, top, right, bottom } = this.getBoundingClientRect()
    for (const frame of frames) {
      const rect = frame.getBoundingClientRect()
      const sx = rect.width / frame.offsetWidth, sy = rect.height / frame.offsetHeight
      left = rect.left + (frame.clientLeft + Math.max(0, left)) * sx
      top = rect.top + (frame.clientTop + Math.max(0, top)) * sy
      right = rect.left + (frame.clientLeft + Math.min(frame.clientWidth, right)) * sx
      bottom = rect.top + (frame.clientTop + Math.min(frame.clientHeight, bottom)) * sy
    }
    if (right <= left || bottom <= top) return { blocked: 'HIDDEN' }
    const x = Math.floor(left + window.top.scrollX), y = Math.floor(top + window.top.scrollY)
    return { x, y, width: Math.ceil(right + window.top.scrollX) - x, height: Math.ceil(bottom + window.top.scrollY) - y }
  }
  const scroll = { block: 'center', inline: 'nearest', behavior: 'instant' }
  for (let i = frames.length - 1; i >= 0; i--) frames[i].scrollIntoView(scroll)
  this.scrollIntoView(scroll)
  // A wrapped link can have whitespace at the center of its bounding box.
  let x, y, blocker, found = false
  for (const box of this.getClientRects()) {
    if (!box.width || !box.height) continue
    x = box.left + box.width / 2
    y = box.top + box.height / 2
    const hit = this.getRootNode().elementFromPoint(x, y)
    blocker = hit?.localName
    let node = hit
    while (node && node !== this) node = node.assignedSlot || node.parentNode || node.host
    if (!node) continue
    found = true
    for (const frame of frames) {
      const rect = frame.getBoundingClientRect()
      x = rect.left + (frame.clientLeft + x) * rect.width / frame.offsetWidth
      y = rect.top + (frame.clientTop + y) * rect.height / frame.offsetHeight
      const cover = frame.getRootNode().elementFromPoint(x, y)
      if (cover !== frame) {
        found = false
        blocker = cover?.localName
        break
      }
    }
    if (found) break
  }
  if (!found) return { blocked: 'COVERED', blocker }
  if (['fill', 'select', 'focus', 'press'].includes(op)) {
    this.focus()
    if (this.getRootNode().activeElement !== this) return { error: 'Cannot focus control' }
  }
  if (op === 'fill') {
    if (!this.readOnly && this.localName === 'input' && ['number', 'date', 'time', 'datetime-local'].includes(this.type)) {
      const probe = this.cloneNode(false)
      probe.value = choice
      if (choice && !probe.value) return { error: 'Invalid value for input type ' + this.type }
      if (this.value !== probe.value) {
        const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set
        setter.call(this, probe.value)
        this.dispatchEvent(new Event('input', { bubbles: true, composed: true }))
        this.dispatchEvent(new Event('change', { bubbles: true }))
      }
      return { filled: true }
    } else if (this.isContentEditable) {
      this.ownerDocument.getSelection().selectAllChildren(this)
    } else if (!this.readOnly && this.matches('textarea,input:not([type]),input:is([type=text],[type=password],[type=email],[type=search],[type=tel],[type=url])')) {
      this.select()
    } else {
      return { error: 'Expected an editable text field' }
    }
  }
  if (op === 'select') {
    if (!this.matches('select:not([multiple])')) return { error: 'Expected a single-choice select' }
    const choices = Array.from(this.options).filter(o => o.value === choice || o.label === choice)
    if (choices.length !== 1) return { error: 'Matched ' + choices.length + ' options. Expected one' }
    if (choices[0].matches(':disabled')) return { error: 'Option is disabled' }
    if (!choices[0].selected) {
      this.selectedIndex = choices[0].index
      this.dispatchEvent(new Event('input', { bubbles: true }))
      this.dispatchEvent(new Event('change', { bubbles: true }))
    }
  }
  return { x, y }
}

async function inspectControl(send, step, objectId) {
  const read = step.op === 'text' || step.op === 'html'
  const args = read ? [step.op, step.offset, step.limit] : [step.op, step.op === 'wait' ? step.state : step.value]
  if (step.verify) args.push(step.verify, !!step.ref, step.within)
  if (step.op === 'scroll') args[1] = { left: step.deltaX ?? 0, top: step.value }
  const { result, exceptionDetails } = await send('Runtime.callFunctionOn', {
    objectId, functionDeclaration: (read ? readContent : prepareControl).toString(),
    arguments: args.map(value => ({ value })), returnByValue: true,
  })
  if (exceptionDetails && step.verify && exceptionDetails.exception?.description?.includes('SyntaxError')) {
    throw problem('INVALID_SELECTOR', 'Invalid verify or within selector', 'Use CSS for the desired control state and optional row selector.')
  }
  if (exceptionDetails || result.value?.error) {
    throw problem('INVALID_CONTROL', result.value?.error || 'Invalid control. Take a new snapshot',
      'Check the control type and current state before trying another action.')
  }
  return result.value
}

const blockers = {
  NOT_FOUND: ['Matched 0 controls', 'Check the name or frame. Use remora wait --target if the page is loading.'],
  DISABLED: ['Control is disabled', 'Check required fields or wait for the control to become enabled.'],
  HIDDEN: ['Control is hidden', 'Check whether its parent menu or dialog needs to be opened.'],
  COVERED: ['Element is covered or not visible', 'Check for an overlay or an open dialog before clicking.'],
  DETACHED: ['Control was removed', 'Take a new snapshot and choose the current control.'],
  ROW_CHANGED: ['The control is outside the expected row', 'Take a fresh snapshot and check the record ID.'],
}

export async function control(send, step, tabId, deadline, active) {
  const started = Date.now()
  const end = Math.min(deadline, started + (step.autoWait || 0))
  for (;;) {
    if (!active()) throw new Error('Disconnected')
    const { objectId, matches = 1, related } = await locate(send, step)
    if (matches === 0 && step.op === 'wait') {
      return { ready: step.state === 'hidden' || step.state === 'detached' }
    }
    const state = objectId ? await inspectControl(send, step, objectId) : { blocked: 'NOT_FOUND' }
    if (!state.blocked) return state
    // Only retry blocked preconditions. Focus, select, upload and input are never replayed.
    const remaining = end - Date.now()
    const stale = step.ref && (state.blocked === 'DETACHED' || state.blocked === 'ROW_CHANGED')
    if (!stale && matches <= 1 && remaining > 0) {
      await new Promise(resolve => setTimeout(resolve, Math.min(remaining, 50)))
      if (Date.now() < end) continue
    }
    const details = { matches, blocker: state.blocker }
    if (step.autoWait) details.waitedMs = Date.now() - started
    if (related?.length) {
      const { doc } = await pageInfo(send)
      details.candidates = related.map(el => describe(el, '@' + tabId + '.' + doc + '.'))
    }
    if (matches > 1) throw problem('AMBIGUOUS', 'Matched ' + matches + ' controls. Expected one',
      'Identify the intended control and use its ref or a more specific selector.', details)
    if (step.verify && state.blocked === 'NOT_FOUND') {
      throw problem('NOT_FOUND', 'No matching control. No click sent.',
        'Check snapshot --context <row> --attrs. Use a fresh @ref or unique selector and keep verify. Copied links may differ from raw href attributes.', details)
    }
    const [message, hint] = blockers[state.blocked]
    throw problem(stale ? 'STALE_REF' : state.blocked, message, hint, details)
  }
}
