/**
 * Visual check for the correction UI.
 *
 * Drives the real built app against the scripted backend and captures the
 * conversation at phone (375px) and wide (1920px) widths. Uses the Chrome
 * DevTools Protocol over the `ws` client already in node_modules, so no new
 * dependency and no browser automation package is needed.
 */
import { spawn } from 'node:child_process'
import { mkdirSync } from 'node:fs'
import WebSocket from 'ws'

const URL = process.env.APP_URL || 'http://localhost:3100/'
const OUT = process.env.OUT_DIR || '/tmp/ziflo-shots'
const CHROME = process.env.CHROME || '/usr/bin/google-chrome'
const PORT = 9222

mkdirSync(OUT, { recursive: true })

const chrome = spawn(CHROME, [
  '--headless=new',
  '--remote-debugging-port=' + PORT,
  '--disable-gpu',
  '--no-sandbox',
  '--autoplay-policy=no-user-gesture-required',
  '--use-fake-ui-for-media-stream',
  '--use-fake-device-for-media-stream',
  '--window-size=1920,1080',
  'about:blank',
], { stdio: 'ignore' })

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

async function targetInfo() {
  for (let i = 0; i < 40; i++) {
    try {
      const res = await fetch(`http://127.0.0.1:${PORT}/json/list`)
      const list = await res.json()
      const page = list.find((t) => t.type === 'page')
      if (page) return page
    } catch {}
    await sleep(250)
  }
  throw new Error('chrome did not start')
}

class CDP {
  constructor(ws) {
    this.ws = ws
    this.id = 0
    this.pending = new Map()
    ws.on('message', (raw) => {
      const msg = JSON.parse(raw)
      if (msg.id && this.pending.has(msg.id)) {
        const { resolve, reject } = this.pending.get(msg.id)
        this.pending.delete(msg.id)
        msg.error ? reject(new Error(JSON.stringify(msg.error))) : resolve(msg.result)
      }
    })
  }
  send(method, params = {}) {
    const id = ++this.id
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject })
      this.ws.send(JSON.stringify({ id, method, params }))
    })
  }
}

async function shot(cdp, name) {
  const { data } = await cdp.send('Page.captureScreenshot', { format: 'png', captureBeyondViewport: false })
  const { writeFileSync } = await import('node:fs')
  writeFileSync(`${OUT}/${name}.png`, Buffer.from(data, 'base64'))
  console.log('captured', name)
}

const main = async () => {
  const target = await targetInfo()
  const ws = new WebSocket(target.webSocketDebuggerUrl, { maxPayload: 256 * 1024 * 1024 })
  await new Promise((r) => ws.once('open', r))
  const cdp = new CDP(ws)

  await cdp.send('Page.enable')
  await cdp.send('Runtime.enable')
  await cdp.send('Emulation.setDeviceMetricsOverride', {
    width: 1920, height: 1080, deviceScaleFactor: 1, mobile: false,
  })
  await cdp.send('Page.navigate', { url: URL })
  await sleep(2500)

  // Start the session from the welcome view.
  await cdp.send('Runtime.evaluate', {
    expression: `document.getElementById('startSessionBtn')?.click(); 'clicked'`,
    awaitPromise: true,
  })
  // Let the scripted conversation play out (turns + corrections).
  await sleep(9000)

  await shot(cdp, 'desktop-1920')

  // Phone width.
  await cdp.send('Emulation.setDeviceMetricsOverride', {
    width: 375, height: 812, deviceScaleFactor: 2, mobile: true,
  })
  await sleep(1200)
  await shot(cdp, 'mobile-375')

  // Open the mobile notes sheet.
  await cdp.send('Runtime.evaluate', {
    expression: `[...document.querySelectorAll('button')].find(b => /Live Notes/.test(b.textContent))?.click(); 'opened'`,
  })
  await sleep(900)
  await shot(cdp, 'mobile-375-notes')

  ws.close()
  chrome.kill()
}

main().catch((err) => {
  console.error(err)
  chrome.kill()
  process.exit(1)
})
