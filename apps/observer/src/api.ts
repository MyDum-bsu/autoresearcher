import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { invoke } from '@tauri-apps/api/core'
import { listen } from '@tauri-apps/api/event'
import type { LeanNode, Snapshot, StreamState } from './types'

export const desktop = Boolean((window as Window & { __TAURI_INTERNALS__?: object }).__TAURI_INTERNALS__)

async function read<T>(path: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(path, { signal, cache: 'no-store', redirect: 'error', credentials: 'same-origin' })
  if (!response.ok) throw new Error(response.status === 409 ? 'Integrity check failed' : 'Read unavailable')
  return response.json() as Promise<T>
}

export const getServer = () => desktop ? invoke<string>('get_server') : Promise.resolve(location.origin)
export const setServer = (url: string) => invoke<string>('configure_server', { url })
export const openExplorer = (opaqueId: string) => invoke<void>('open_explorer_window', { opaqueId })

export function useGraph(opaqueId: string, digest: string) {
  return useQuery({
    queryKey: ['graph', opaqueId, digest],
    enabled: Boolean(opaqueId),
    queryFn: ({ signal }) => desktop
      ? invoke<LeanNode[]>('load_graph', { opaqueId })
      : read<LeanNode[]>('/api/archives/' + encodeURIComponent(opaqueId) + '/graph', signal),
  })
}

export async function readTail(address: string): Promise<string> {
  const response = await (desktop
    ? invoke<{ text: string }>('read_tail', { address })
    : read<{ text: string }>('/api/herdr/' + encodeURIComponent(address) + '/tail'))
  return response.text
}

type StreamEvent =
  | { kind: 'resnapshot'; data: Snapshot }
  | { kind: 'connected' | 'reconnecting' | 'update' }

// Only the browser uses same-origin HTTP. On the desktop even the reconnect
// cursor, HTTP framing and credential handling stay on the Rust side.
function subscribe(handler: (event: StreamEvent) => void) {
  if (desktop) {
    let closed = false
    const unlisten = listen<StreamEvent>('observer-stream', ({ payload }) => {
      if (!closed) handler(payload)
    })
    void unlisten.then(() => !closed && invoke('start_stream')).catch(() => {
      if (!closed) handler({ kind: 'reconnecting' })
    })
    return () => {
      closed = true
      void unlisten.then(remove => remove()).catch(() => {})
    }
  }
  let source: EventSource
  let restart: number | undefined
  const connect = () => {
    source = new EventSource('/api/events')
    source.onopen = () => handler({ kind: 'connected' })
    source.onerror = () => {
      handler({ kind: 'reconnecting' })
      // Keep the browser's Last-Event-ID on ordinary disconnects. A closed
      // EventSource (for example after an unavailable proxy) cannot retry.
      if (source.readyState === EventSource.CLOSED) restart = window.setTimeout(connect, 5000)
    }
    source.addEventListener('reconnect', () => handler({ kind: 'reconnecting' }))
    source.addEventListener('update', () => handler({ kind: 'update' }))
    source.addEventListener('resnapshot', event => {
      try {
        handler({ kind: 'resnapshot', data: JSON.parse(event.data) as Snapshot })
      } catch {
        handler({ kind: 'update' })
      }
    })
  }
  connect()
  return () => {
    window.clearTimeout(restart)
    source.onerror = null
    source.close()
  }
}

export function useObserver(revision: number) {
  const cache = useQueryClient()
  const [state, setState] = useState<StreamState>('Connecting')
  const query = useQuery({
    queryKey: ['snapshot', revision],
    queryFn: ({ signal }) => desktop ? invoke<Snapshot>('get_snapshot') : read<Snapshot>('/api/snapshot', signal),
    staleTime: Infinity,
    // A failed invalidation must recover even if the ledger goes idle.
    refetchInterval: q => q.state.status === 'error' ? 5000 : false,
  })
  useEffect(() => {
    const key = ['snapshot', revision]
    setState('Connecting')
    return subscribe(event => {
      switch (event.kind) {
        case 'reconnecting': setState('Reconnecting'); break
        case 'connected': setState('Connected'); break
        case 'update':
          setState('Connected')
          void cache.invalidateQueries({ queryKey: key })
          break
        case 'resnapshot':
          setState('Connected')
          void cache.cancelQueries({ queryKey: key })
          cache.setQueryData(key, event.data)
      }
    })
  }, [cache, revision])
  return { ...query, state }
}
