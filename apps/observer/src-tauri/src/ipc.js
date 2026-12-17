// Use the WebKit message bridge directly for JSON commands. Tauri's default
// fetch-first transport would violate the bundled main CSP on every startup.
(() => {
  const key = __INVOKE_KEY__
  const stringify = JSON.stringify.bind(JSON)
  const send = window.ipc.postMessage.bind(window.ipc)
  Object.defineProperty(window.__TAURI_INTERNALS__, 'postMessage', {
    value: ({ cmd, callback, error, payload }) => {
      send(stringify({
        cmd, callback, error, payload: payload ?? {},
        options: { customProtocolIpcBlocked: true },
        __TAURI_INVOKE_KEY__: key
      }))
    }
  })
})()
