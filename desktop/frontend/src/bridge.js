// The page's side of the window: the Go methods Wails binds, and its events.
const go = () => window.go.main.App
export const App = new Proxy({}, { get: (_, name) => (...args) => go()[name](...args) })
export const on = (name, fn) => window.runtime.EventsOn(name, fn)

// request asks tend's bridge something; see cmd/tend/desktopbridge.go.
export async function request(method, params = {}) {
  const raw = await App.Request({ method, ...params })
  return typeof raw === 'string' ? JSON.parse(raw) : raw
}

export function b64ToBytes(b64) {
  const bin = atob(b64)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

export function bytesToB64(bytes) {
  let bin = ''
  const step = 0x8000
  for (let i = 0; i < bytes.length; i += step) bin += String.fromCharCode.apply(null, bytes.subarray(i, i + step))
  return btoa(bin)
}
