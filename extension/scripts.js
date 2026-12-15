import { problem } from './page.js'

// Debugger.enable replays already parsed scripts, including isolated worlds.
// Only keep named JavaScript from the current page's own execution context.
export function parsedScript(list, script) {
  const context = script.executionContextAuxData
  if (!context?.isDefault || context.frameId !== list.frameId || script.scriptLanguage === 'WebAssembly') return
  if (!/^(https?|webpack|webpack-internal):\/\//i.test(script.url)) return
  const url = script.url.split(/[?#]/)[0].replace(/^(https?:\/\/)[^/]*@/i, '$1').slice(0, 500)
  list.items.push({ id: script.scriptId, url, hash: script.hash, length: script.length,
    startLine: script.startLine + 1, sourceMap: !!script.sourceMapURL })
}

export async function inspectScripts(session, task, deadline, active) {
  const { send } = session
  const { frameTree: { frame } } = await send('Page.getFrameTree')
  session.scripts = { frameId: frame.id, items: [] }
  try {
    await send('Debugger.enable')
    await send('Debugger.setSkipAllPauses', { skip: true })
    const filter = task.filter?.toLowerCase()
    const scripts = session.scripts.items.filter(s => !filter || s.url.toLowerCase().includes(filter))
    if (task.op === 'scripts') {
      const page = scripts.slice(task.offset, task.offset + task.limit)
      const next = task.offset + page.length
      return { scripts: page, total: scripts.length, nextOffset: next < scripts.length ? next : null }
    }
    if (task.op === 'source') {
      const script = scripts.find(s => s.id === task.id)
      if (!script) throw problem('SCRIPT_NOT_FOUND', 'Script not found in the current page',
        'Run remora scripts again after navigation or reload.')
      const { scriptSource } = await send('Debugger.getScriptSource', { scriptId: script.id })
      const bytes = new TextEncoder().encode(scriptSource)
      const digest = await crypto.subtle.digest('SHA-256', bytes)
      const sha256 = Array.from(new Uint8Array(digest), n => n.toString(16).padStart(2, '0')).join('')
      const info = { script, sha256, bytes: bytes.length }
      if (task.action === 'compare') return info
      if (task.action === 'output') {
        if (bytes.length > task.maxBytes) throw new Error('Source exceeds the 16 MiB file limit')
        const reader = new FileReader()
        const data = await new Promise((resolve, reject) => {
          reader.onload = () => resolve(reader.result.split(',')[1])
          reader.onerror = () => reject(reader.error)
          reader.readAsDataURL(new Blob([bytes]))
        })
        return { ...info, data }
      }
      const truncated = bytes.length > task.maxBytes
      const source = new TextDecoder().decode(bytes.subarray(0, task.maxBytes), { stream: truncated })
      return { ...info, source, truncated }
    }
    const matches = [], skipped = []
    let scanned = 0, truncated = false
    scan: for (let pos = 0; pos < scripts.length;) {
      if (!active()) throw new Error('Disconnected')
      if (Date.now() >= deadline) {
        truncated = true
        break
      }
      // CDP returns entire matching lines. Search small scripts together, large bundles alone.
      const batch = []
      let length = 0
      while (pos < scripts.length && batch.length < 8) {
        const script = scripts[pos]
        if (batch.length && length + script.length > 1024 * 1024) break
        batch.push(script)
        length += script.length
        pos++
      }
      const replies = await Promise.all(batch.map(({ id }) =>
        send('Debugger.searchInContent', {
          scriptId: id, query: task.query, caseSensitive: true, isRegex: false,
        }).catch(error => {
          if (!/No script|Could not find script|Script not found/i.test(error.message)) throw error
          return null
        })))
      for (const [i, response] of replies.entries()) {
        const { id, url } = batch[i]
        if (!response) {
          skipped.push(id)
          continue
        }
        scanned++
        // A minified bundle may put all matches on one very long line.
        for (const { lineNumber, lineContent } of response.result) {
          let at = lineContent.indexOf(task.query)
          while (at !== -1) {
            if (matches.length === task.limit) {
              truncated = true
              break scan
            }
            const start = Math.max(0, at - 100)
            matches.push({ id, url, line: lineNumber + 1, column: at + 1,
              snippet: lineContent.slice(start, at + Math.min(task.query.length, 200) + 100) })
            at = lineContent.indexOf(task.query, at + task.query.length)
          }
        }
      }
    }
    return { matches, scanned, total: scripts.length, skipped, truncated }
  } finally {
    delete session.scripts
    await send('Debugger.disable').catch(() => {})
  }
}
