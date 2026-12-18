/**
 * Centralized API Client for Bisync Hub Cockpit
 * Guarantees CSRF header 'X-Dashboard-Request: 1' and consistent JSON handling
 */

export class ApiError extends Error {
  status: number
  data: any

  constructor(message: string, status: number, data?: any) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.data = data
  }
}

export const DEFAULT_TIMEOUT_MS = 15000

export interface ApiOptions {
  headers?: Record<string, string>
  signal?: AbortSignal
  timeoutMs?: number
}

export interface RequestOptions extends Omit<RequestInit, 'headers'> {
  headers?: HeadersInit | Record<string, string>
  timeoutMs?: number
}

function normalizeApiOptions(
  opts?: ApiOptions | Record<string, string>
): { headers?: Record<string, string>; signal?: AbortSignal; timeoutMs?: number } {
  if (!opts) return {}
  const { headers, signal, timeoutMs, ...rest } = opts as ApiOptions & Record<string, any>

  if (headers && typeof headers === 'object') {
    return {
      headers: { ...headers, ...rest },
      signal,
      timeoutMs,
    }
  }

  const remainingKeys = Object.keys(rest)
  const mergedHeaders = remainingKeys.length > 0 ? (rest as Record<string, string>) : undefined

  return {
    headers: mergedHeaders,
    signal,
    timeoutMs,
  }
}

function createMergedSignal(userSignal?: AbortSignal | null, timeoutMs: number = DEFAULT_TIMEOUT_MS): {
  signal: AbortSignal
  isTimedOut: () => boolean
  cleanup: () => void
} {
  const controller = new AbortController()
  let timedOut = false
  let timer: any = null

  if (timeoutMs > 0) {
    timer = setTimeout(() => {
      timedOut = true
      controller.abort(new DOMException(`Request timed out after ${timeoutMs}ms`, 'TimeoutError'))
    }, timeoutMs)
  }

  if (userSignal) {
    if (userSignal.aborted) {
      controller.abort(userSignal.reason)
    } else {
      const onAbort = () => controller.abort(userSignal.reason)
      userSignal.addEventListener('abort', onAbort, { once: true })
      return {
        signal: controller.signal,
        isTimedOut: () => timedOut,
        cleanup: () => {
          if (timer) clearTimeout(timer)
          userSignal.removeEventListener('abort', onAbort)
        },
      }
    }
  }

  return {
    signal: controller.signal,
    isTimedOut: () => timedOut,
    cleanup: () => {
      if (timer) clearTimeout(timer)
    },
  }
}

async function request<T = any>(endpoint: string, options: RequestOptions = {}): Promise<T> {
  const headers = new Headers(options.headers || {})
  headers.set('X-Dashboard-Request', '1')
  if (!headers.has('Content-Type') && options.body && typeof options.body === 'string') {
    headers.set('Content-Type', 'application/json')
  }

  const timeoutMs = options.timeoutMs !== undefined ? options.timeoutMs : DEFAULT_TIMEOUT_MS
  const { signal, isTimedOut, cleanup } = createMergedSignal(options.signal, timeoutMs)

  let res: Response
  try {
    res = await fetch(endpoint, {
      ...options,
      headers,
      signal,
    })
  } catch (err: any) {
    cleanup()
    if (isTimedOut()) {
      throw new ApiError(`Request timed out after ${timeoutMs}ms`, 408)
    }
    throw err
  }

  try {
    const contentType = res.headers.get('content-type') || ''
    let data: any = null

    if (contentType.includes('application/json')) {
      try {
        data = await res.json()
      } catch (_) {
        data = null
      }
    } else {
      try {
        data = await res.text()
      } catch (_) {
        data = null
      }
    }

    if (!res.ok) {
      const message =
        (data && typeof data === 'object' && (data.error || data.msg || data.message)) ||
        (typeof data === 'string' && data.trim()) ||
        `HTTP ${res.status}: ${res.statusText}`
      throw new ApiError(message, res.status, data)
    }

    return data as T
  } finally {
    cleanup()
  }
}

export async function downloadBlob(
  url: string,
  filename: string,
  options?: ApiOptions | Record<string, string>
): Promise<void> {
  const opts = normalizeApiOptions(options)
  const headers = new Headers(opts.headers || {})
  headers.set('X-Dashboard-Request', '1')

  const timeoutMs = opts.timeoutMs !== undefined ? opts.timeoutMs : DEFAULT_TIMEOUT_MS
  const { signal, isTimedOut, cleanup } = createMergedSignal(opts.signal, timeoutMs)

  let res: Response
  try {
    res = await fetch(url, {
      method: 'GET',
      headers,
      signal,
    })
  } catch (err: any) {
    cleanup()
    if (isTimedOut()) {
      throw new ApiError(`Request timed out after ${timeoutMs}ms`, 408)
    }
    throw err
  }

  try {
    if (!res.ok) {
      let data: any = null
      const contentType = res.headers.get('content-type') || ''
      if (contentType.includes('application/json')) {
        try {
          data = await res.json()
        } catch (_) {
          data = null
        }
      } else {
        try {
          data = await res.text()
        } catch (_) {
          data = null
        }
      }
      const message =
        (data && typeof data === 'object' && (data.error || data.msg || data.message)) ||
        (typeof data === 'string' && data.trim()) ||
        `HTTP ${res.status}: ${res.statusText}`
      throw new ApiError(message, res.status, data)
    }

    const blob = await res.blob()
    const createUrl = typeof window !== 'undefined' && window.URL && typeof window.URL.createObjectURL === 'function'
      ? window.URL.createObjectURL.bind(window.URL)
      : null
    const revokeUrl = typeof window !== 'undefined' && window.URL && typeof window.URL.revokeObjectURL === 'function'
      ? window.URL.revokeObjectURL.bind(window.URL)
      : () => {}

    if (createUrl && typeof document !== 'undefined') {
      const objectUrl = createUrl(blob)
      const link = document.createElement('a')
      link.href = objectUrl
      link.download = filename
      document.body.appendChild(link)
      link.click()
      document.body.removeChild(link)
      revokeUrl(objectUrl)
    }
  } finally {
    cleanup()
  }
}

function serializeBody(body: any): any {
  if (body === undefined || body === null) return undefined
  if (typeof FormData !== 'undefined' && body instanceof FormData) {
    return body
  }
  if (typeof Blob !== 'undefined' && body instanceof Blob) {
    return body
  }
  if (typeof URLSearchParams !== 'undefined' && body instanceof URLSearchParams) {
    return body
  }
  if (typeof body === 'string') {
    return body
  }
  return JSON.stringify(body)
}

export const api = {
  get<T = any>(url: string, options?: ApiOptions | Record<string, string>): Promise<T> {
    const opts = normalizeApiOptions(options)
    return request<T>(url, { method: 'GET', ...opts })
  },

  post<T = any>(url: string, body?: any, options?: ApiOptions | Record<string, string>): Promise<T> {
    const opts = normalizeApiOptions(options)
    return request<T>(url, {
      method: 'POST',
      ...opts,
      body: serializeBody(body),
    })
  },

  put<T = any>(url: string, body?: any, options?: ApiOptions | Record<string, string>): Promise<T> {
    const opts = normalizeApiOptions(options)
    return request<T>(url, {
      method: 'PUT',
      ...opts,
      body: serializeBody(body),
    })
  },

  delete<T = any>(url: string, options?: ApiOptions | Record<string, string>): Promise<T> {
    const opts = normalizeApiOptions(options)
    return request<T>(url, { method: 'DELETE', ...opts })
  },

  downloadBlob(url: string, filename: string, options?: ApiOptions | Record<string, string>): Promise<void> {
    return downloadBlob(url, filename, options)
  },
}

