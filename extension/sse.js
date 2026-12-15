// Keep only counters. Native EventSource gives us parsed events. For fetch
// and XHR, CDP supplies the buffered prefix and subsequent base64 chunks.
export function countEvent(stats, event, data) {
  let name = event
  if (!name || name === 'message') {
    if (data.trim() === '[DONE]') name = 'done'
    else if (data.trimStart().startsWith('{')) {
      try {
        const obj = JSON.parse(data)
        name = obj.event || obj.type
      } catch {
        // Plain text is valid SSE data.
      }
    }
  }
  if (typeof name !== 'string' || !/^[\w.:-]{1,64}$/.test(name)) name = 'message'
  const counts = stats.eventCounts
  if (!Object.hasOwn(counts, name) && Object.keys(counts).length >= 64) name = 'other'
  counts[name] = (counts[name] || 0) + 1
  stats.total++
  if (name === 'done' || name === 'message_end') stats.done++
  if (/error/i.test(name)) stats.errors++
}

export function startStream(entry, send) {
  const stats = entry.sse = { total: 0, eventCounts: Object.create(null), done: 0, errors: 0, partial: false }
  if (entry.type === 'EventSource') return
  const decoder = new TextDecoder()
  let buffer = '', skipping = false, received = false
  function parse(text) {
    // Normalize CRLF (including a CR split across two chunks) and bare CR.
    buffer += text
    const tail = buffer.endsWith('\r') ? '\r' : ''
    const blocks = buffer.slice(0, buffer.length - tail.length).replace(/\r\n?/g, '\n').split('\n\n')
    buffer = blocks.pop() + tail
    for (const block of blocks) {
      if (skipping) {
        skipping = false
        continue
      }
      let event = ''
      const data = []
      for (const line of block.split('\n')) {
        if (line.startsWith('event:')) event = line.slice(6).trim()
        if (line === 'data' || line.startsWith('data:')) data.push(line.slice(5).replace(/^ /, ''))
      }
      if (data.length) countEvent(stats, event, data.join('\n'))
    }
    if (buffer.length > 65536) {
      skipping = stats.partial = true
      buffer = buffer.slice(-2)
    }
  }
  function chunk(data) {
    if (!data) return
    received = true
    parse(decoder.decode(Uint8Array.from(atob(data), c => c.charCodeAt(0)), { stream: true }))
  }
  const { requestId } = entry
  const ready = send('Network.streamResourceContent', { requestId }).then(
    result => chunk(result.bufferedData), () => { stats.partial = true })
  return {
    push(data) { ready.then(() => chunk(data)) },
    async finish() {
      await ready
      if (entry.state !== 'finished') stats.partial = true
      else if (!received) {
        // Short responses can finish before Chrome enables streaming.
        try {
          const result = await send('Network.getResponseBody', { requestId })
          stats.partial = false
          if (result.base64Encoded) chunk(result.body)
          else parse(result.body)
        } catch {
          stats.partial = true
        }
      }
      parse(decoder.decode() + (buffer.endsWith('\r') ? '\n' : ''))
      if (buffer.split('\n').some(line => line.trim() && !line.startsWith(':'))) stats.partial = true
      delete entry.stream
    },
  }
}
