import pairing from './pairing.js'
import { execute, disconnect } from './browser.js'

let socket
let enabled = false
const encoder = new TextEncoder()
const key = crypto.subtle.importKey('raw', encoder.encode(pairing.key), { name: 'HMAC', hash: 'SHA-256' }, false, ['sign'])

async function proof(message) {
  const bytes = await crypto.subtle.sign('HMAC', await key, encoder.encode(message))
  return Array.from(new Uint8Array(bytes), b => b.toString(16).padStart(2, '0')).join('')
}

function badge(text, title, color) {
  chrome.action.setBadgeText({ text })
  chrome.action.setBadgeBackgroundColor({ color })
  chrome.action.setTitle({ title: 'Remora · ' + title })
}

function connect() {
  if (!enabled || socket) return
  badge('...', 'Waiting for remora start', '#a66317')
  const nonce = crypto.randomUUID()
  const ws = new WebSocket('ws://127.0.0.1:' + pairing.port + '/browser?nonce=' + nonce)
  socket = ws
  let heartbeat, reloading = false
  ws.onmessage = async event => {
    let message
    try {
      message = JSON.parse(event.data)
    } catch {
      return ws.close()
    }
    if (heartbeat) {
      if (!message?.task || !message.id) return ws.close()
      return handleTask(message)
    }
    const hello = message
    if (!hello?.challenge || hello.proof !== await proof('server:' + nonce)) return ws.close()
    const response = await proof('browser:' + hello.challenge)
    if (ws !== socket || ws.readyState !== WebSocket.OPEN) return
    ws.send(JSON.stringify({ proof: response, version: chrome.runtime.getManifest().version, canReload: true }))
    badge('ON', 'Connected · Click to pause', '#167561')
    // Chrome 116+ refreshes the service worker idle timer on WebSocket traffic.
    heartbeat = setInterval(() => ws.send('{}'), 20000)
  }
  async function handleTask({ id, task }) {
    if (task.op === 'reloadExtension') {
      ws.send(JSON.stringify({ id, result: { ok: true, reloading: true } }))
      reloading = true
      ws.close()
      return
    }
    const result = await execute(task, () => ws === socket && enabled)
    if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ id, result }))
  }
  ws.onclose = () => {
    clearInterval(heartbeat)
    if (ws !== socket) return
    socket = undefined
    disconnect()
    if (reloading) return chrome.runtime.reload()
    if (enabled) {
      badge('...', 'Waiting for remora start', '#a66317')
      setTimeout(connect, 2500)
    }
  }
}

async function setEnabled(value) {
  enabled = value
  if (enabled) {
    connect()
    await chrome.alarms.create('connect', { periodInMinutes: 0.5 })
  } else {
    socket?.close()
    socket = undefined
    await disconnect()
    badge('OFF', 'Click to connect', '#64748b')
    await chrome.alarms.clear('connect')
  }
}

chrome.action.onClicked.addListener(async () => {
  const { enabled } = await chrome.storage.local.get('enabled')
  await chrome.storage.local.set({ enabled: !enabled })
})
chrome.storage.onChanged.addListener((changes, area) => {
  if (area === 'local' && changes.enabled) setEnabled(changes.enabled.newValue)
})
chrome.alarms.onAlarm.addListener(connect)
chrome.storage.local.get('enabled').then(({ enabled }) => setEnabled(Boolean(enabled)))
