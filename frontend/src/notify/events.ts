import { getSettingsSources } from "@/api/settings.ts";
import i18n from "@/i18n/index.ts"
import { notify } from "@/notify/index.ts"
import { mutations, state } from "@/store/index.ts"
import type { JsonValue } from "@/types/settings.ts"
import type { SourceInfoUpdate } from "@/types/sources.ts"
import { getObjectProperty } from "@/utils/browser/object.ts"
import { globalVars } from "@/utils/config/constants.ts"

const RECONNECT_DELAY_MS = 5000
const SHUTDOWN_MESSAGE = 'the server is shutting down'

/** A string for most events, already an object for some. */
type EventPayload = string | Record<string, JsonValue>

interface ServerEvent {
  eventType: string
  message: EventPayload
}
let eventSrc: EventSource | null = null
let reconnectTimeout: ReturnType<typeof setTimeout> | null = null
let isManuallyClosed = false
let authenticationFailed = false
let hasShownShutdownMessage = false
let sourceInfoRequestSeq = 0

async function updateSourceInfo(): Promise<void> {
  const seq = ++sourceInfoRequestSeq
  try {
    const sourceinfo = await getSettingsSources()
    if (seq !== sourceInfoRequestSeq) return
    mutations.updateSourceInfo(sourceinfo)
  } catch (err) {
    console.error('Error refreshing source info:', err)
  }
}

function cleanup(): void {
  if (eventSrc) {
    isManuallyClosed = true
    eventSrc.close()
    eventSrc = null
  }
}

function scheduleReconnect(): void {
  if (authenticationFailed) {
    console.log('🚫 Not reconnecting due to authentication failure')
    return
  }

  reconnectTimeout = setTimeout(() => {
    console.log('🔁 Attempting SSE reconnect...')
    void setupSSE()
  }, RECONNECT_DELAY_MS)
}

function clearReconnect(): void {
  if (reconnectTimeout) {
    clearTimeout(reconnectTimeout)
    reconnectTimeout = null
  }
}

function eventsUrl(): string {
  return `${globalVars.baseURL}api/events?sessionId=${state.sessionId}`
}

/** Checks for authentication before setting up EventSource, which hides the status code */
async function testEventsEndpoint(): Promise<boolean> {
  try {
    const response = await fetch(eventsUrl(), {
      method: 'GET',
      credentials: 'same-origin', // Ensure cookies are sent for SSE authentication
      headers: {
        'Accept': 'text/event-stream',
        'Cache-Control': 'no-cache'
      }
    })
    if (response.status === 401) {
      console.log('🚫 Events endpoint returned 401, authentication failed')
      authenticationFailed = true
      return false
    }
    // Close the test connection immediately
    void response.body?.cancel()
    return true
  } catch (_error) {
    // For network errors (like ERR_CONNECTION_REFUSED), we'll try the EventSource anyway
    // Only actual 401 responses should stop reconnection
    return true
  }
}

async function setupSSE(): Promise<void> {
  if (!authenticationFailed) {
    const isAuthenticated = await testEventsEndpoint()
    if (!isAuthenticated) {
      console.log('🚫 Authentication failed, not setting up EventSource')
      authenticationFailed = true
      notify.showError(i18n.global.t('events.authenticationFailed'))
      return
    }
  }

  eventSrc = new EventSource(eventsUrl())
  isManuallyClosed = false

  eventSrc.onopen = () => {
    if (!state.realtimeActive) {
      console.log('✅ SSE connected')
    }
    if (state.realtimeDownCount > 1) {
      notify.showSuccessToast(i18n.global.t('events.reconnected'))
    }
    clearReconnect()
    mutations.setRealtimeActive(true)
    void updateSourceInfo()
    // Reset authentication failure flag on successful connection
    authenticationFailed = false
    // Reset shutdown message flag on successful reconnection
    hasShownShutdownMessage = false
  }

  eventSrc.onmessage = event => {
    try {
      const { eventType, message }: ServerEvent = JSON.parse(event.data)
      eventRouter(eventType, message)
    } catch (err) {
      console.error('Error parsing SSE:', err, event.data)
    }
  }

  eventSrc.onerror = e => {
    console.warn('❌ SSE connection error', e)
    cleanup()
    mutations.setRealtimeActive(false)
    mutations.updateSourceInfo('error')
    // Don't reconnect if authentication has failed
    if (authenticationFailed) {
      console.log('🚫 Not reconnecting due to authentication failure')
      return
    }
    if (state.realtimeDownCount === 2 && !isManuallyClosed) {
      notify.showErrorToast(i18n.global.t('events.connectionLost'))
    }
    scheduleReconnect()
  }
}

export function startSSE(): void {
  authenticationFailed = false
  void setupSSE()
}

export function startOnlyOfficeSSE(): void {
  startSSE()
}

export function stopSSE(): void {
  cleanup()
}

function eventRouter(eventType: string, message: EventPayload): void {
  switch (eventType) {
    case 'heartbeat':
      // Ignore heartbeat messages as they're just for keeping the connection alive
      return

    case 'notification':
      if (message === SHUTDOWN_MESSAGE) {
        if (!hasShownShutdownMessage) {
          notify.showErrorToast(i18n.global.t('events.serverShutdown'))
          hasShownShutdownMessage = true
        }
        mutations.setRealtimeActive(false)
        cleanup()
        scheduleReconnect()
      }
      break

    case 'watchDirChange':
      mutations.setWatchDirChangeAvailable()
      break

    case 'sourceUpdate':
      try {
        const sources: Record<string, SourceInfoUpdate> = JSON.parse(String(message))
        // SSE entries (ReducedIndex) never include scopeQuota. Keep the quota already loaded
        // from /api/settings/sources instead of letting the update clear it.
        for (const [name, entry] of Object.entries(sources)) {
          if (entry && typeof entry === 'object' && entry.scopeQuota === undefined) {
            entry.scopeQuota = getObjectProperty(state.sources.info, name)?.scopeQuota
          }
        }
        mutations.updateSourceInfo(sources)
        // Uploads and deletions change scope quota usage, which SSE entries do not carry.
        void updateSourceInfo()
      } catch (err) {
        console.error('Error parsing sourceUpdate message:', err, message)
      }
      break

    case 'acknowledge':
      if (!state.realtimeActive) {
        notify.showSuccessToast(i18n.global.t('events.reconnected'))
      }
      mutations.setRealtimeActive(true)
      break

    case 'onlyOfficeLog':
      window.dispatchEvent(new CustomEvent('onlyOfficeLogEvent', { detail: message }))
      break

    case 'fileWatch':
      try {
        const detail: EventPayload = typeof message === 'string' ? JSON.parse(message) : message
        window.dispatchEvent(new CustomEvent('fileWatchEvent', { detail }))
      } catch (error) {
        console.error('Error dispatching file watch event:', error)
      }
      break

    default:
      console.log('Unknown SSE event:', eventType, message)
  }
}
