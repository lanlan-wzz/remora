// One temporary rule per tab. Chrome's Fetch domain intercepts both fetch and
// XMLHttpRequest without replacing application code or changing other tabs.
export function routeStatus(rule) {
  if (!rule) return { routing: false }
  const { url, header, expiresAt, hits, errors } = rule
  return { routing: true, url, header, expiresAt, hits, errors }
}

export async function clearRoute(session) {
  const rule = session.route
  if (!rule) return
  clearTimeout(rule.timer)
  delete session.route
  await session.send('Fetch.disable')
  await session.send('Page.disable')
}

export async function setRoute(session, task) {
  const target = new URL(task.url)
  if (session.route) throw new Error('Clear the existing rule with route clear before replacing it')
  const { frameTree: { frame } } = await session.send('Page.getFrameTree')
  const rule = {
    url: target.href, origin: target.origin, path: target.pathname,
    frameId: frame.id, pageOrigin: frame.securityOrigin,
    header: task.header, value: task.value, expiresAt: Date.now() + task.ttlMs, hits: 0, errors: 0,
  }
  await session.send('Page.enable')
  session.route = rule
  try {
    const patterns = ['Fetch', 'XHR'].map(resourceType => ({
      urlPattern: rule.origin + '/*', resourceType, requestStage: 'Request',
    }))
    await session.send('Fetch.enable', { patterns })
  } catch (error) {
    delete session.route
    await session.send('Page.disable').catch(() => {})
    throw error
  }
  rule.timer = setTimeout(() => clearRoute(session).catch(() => {}), task.ttlMs)
}

export async function handleRouteEvent(session, event, p) {
  const rule = session.route
  if (event === 'Page.frameNavigated') {
    if (rule && !p.frame.parentId && p.frame.securityOrigin !== rule.pageOrigin) {
      await clearRoute(session).catch(() => {})
    }
    return
  }
  const { requestId, request } = p
  const url = new URL(request.url)
  const match = rule && request.method !== 'OPTIONS' && p.frameId === rule.frameId && Date.now() < rule.expiresAt &&
    url.origin === rule.origin && (url.pathname === rule.path ||
      url.pathname.startsWith(rule.path.endsWith('/') ? rule.path : rule.path + '/'))
  if (match) {
    const headers = Object.entries(request.headers)
      .filter(([name]) => name.toLowerCase() !== rule.header.toLowerCase())
      .map(([name, value]) => ({ name, value }))
    headers.push({ name: rule.header, value: rule.value })
    try {
      await session.send('Fetch.continueRequest', { requestId, headers })
      rule.hits++
    } catch {
      // A matched write must not silently fall back to the original service.
      rule.errors++
      await session.send('Fetch.failRequest', { requestId, errorReason: 'Failed' }).catch(() => {})
    }
  } else {
    await session.send('Fetch.continueRequest', { requestId }).catch(() => {})
  }
}
