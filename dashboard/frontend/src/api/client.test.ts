import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { api, ApiError } from './client'

describe('api client', () => {
  const originalFetch = globalThis.fetch

  beforeEach(() => {
    vi.restoreAllMocks()
  })

  afterEach(() => {
    globalThis.fetch = originalFetch
  })

  describe('ApiError', () => {
    it('constructs with message, status, and optional data', () => {
      const err = new ApiError('Not found', 404, { detail: 'missing' })
      expect(err).toBeInstanceOf(Error)
      expect(err.name).toBe('ApiError')
      expect(err.message).toBe('Not found')
      expect(err.status).toBe(404)
      expect(err.data).toEqual({ detail: 'missing' })
    })
  })

  describe('request headers & methods', () => {
    it('injects X-Dashboard-Request header into GET requests', async () => {
      let capturedRequest: { url: string; init?: RequestInit } | null = null
      globalThis.fetch = vi.fn().mockImplementation(async (url, init) => {
        capturedRequest = { url, init }
        return new Response(JSON.stringify({ status: 'ok' }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      })

      const res = await api.get('/api/test')
      expect(res).toEqual({ status: 'ok' })
      expect(capturedRequest).not.toBeNull()
      const headers = capturedRequest!.init?.headers as Headers
      expect(headers.get('X-Dashboard-Request')).toBe('1')
      expect(capturedRequest!.init?.method).toBe('GET')
    })

    it('serializes JSON body and sets Content-Type on POST requests', async () => {
      let capturedBody: any = null
      let capturedHeaders: any = null

      globalThis.fetch = vi.fn().mockImplementation(async (_url, init) => {
        capturedBody = init?.body
        capturedHeaders = init?.headers
        return new Response(JSON.stringify({ created: true }), {
          status: 201,
          headers: { 'Content-Type': 'application/json' },
        })
      })

      const payload = { profile: 'default', dry_run: true }
      const res = await api.post('/api/sync', payload)

      expect(res).toEqual({ created: true })
      expect(capturedBody).toBe(JSON.stringify(payload))
      const headers = capturedHeaders as Headers
      expect(headers.get('Content-Type')).toBe('application/json')
      expect(headers.get('X-Dashboard-Request')).toBe('1')
    })

    it('supports PUT and DELETE requests', async () => {
      let putMethod = ''
      let deleteMethod = ''

      globalThis.fetch = vi.fn().mockImplementation(async (_url, init) => {
        if (init?.method === 'PUT') putMethod = init.method
        if (init?.method === 'DELETE') deleteMethod = init.method
        return new Response(JSON.stringify({ success: true }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      })

      await api.put('/api/profiles/test', { remote: 'gdrive:' })
      expect(putMethod).toBe('PUT')

      await api.delete('/api/profiles/test')
      expect(deleteMethod).toBe('DELETE')
    })
  })

  describe('error handling', () => {
    it('throws ApiError with error message from JSON error payload', async () => {
      globalThis.fetch = vi.fn().mockImplementation(async () => {
        return new Response(JSON.stringify({ error: 'Lock already acquired' }), {
          status: 409,
          headers: { 'Content-Type': 'application/json' },
        })
      })

      await expect(api.post('/api/sync')).rejects.toThrow(ApiError)
      try {
        await api.post('/api/sync')
      } catch (err: any) {
        expect(err.status).toBe(409)
        expect(err.message).toBe('Lock already acquired')
      }
    })

    it('throws ApiError with statusText when HTML/plain-text 502 is returned', async () => {
      globalThis.fetch = vi.fn().mockImplementation(async () => {
        return new Response('<html>502 Bad Gateway</html>', {
          status: 502,
          statusText: 'Bad Gateway',
          headers: { 'Content-Type': 'text/html' },
        })
      })

      await expect(api.get('/api/health')).rejects.toThrow(ApiError)
      try {
        await api.get('/api/health')
      } catch (err: any) {
        expect(err.status).toBe(502)
        expect(err.message).toContain('502')
      }
    })
  })

  describe('request timeout and AbortSignal support (FINDING-FE-04)', () => {
    it('aborts with ApiError (status 408) when request exceeds custom timeoutMs', async () => {
      globalThis.fetch = vi.fn().mockImplementation(
        (_url, init?: RequestInit) =>
          new Promise((_, reject) => {
            if (init?.signal) {
              init.signal.addEventListener('abort', () => {
                reject(new DOMException('The operation was aborted', 'AbortError'))
              })
            }
          })
      )

      await expect(
        api.get('/api/slow-endpoint', { timeoutMs: 50 })
      ).rejects.toThrow(ApiError)

      try {
        await api.get('/api/slow-endpoint', { timeoutMs: 50 })
      } catch (err: any) {
        expect(err).toBeInstanceOf(ApiError)
        expect(err.status).toBe(408)
        expect(err.message).toContain('timed out')
      }
    })

    it('honors caller AbortSignal and aborts immediately', async () => {
      const controller = new AbortController()

      globalThis.fetch = vi.fn().mockImplementation(
        (_url, init?: RequestInit) =>
          new Promise((_, reject) => {
            if (init?.signal) {
              init.signal.addEventListener('abort', () => {
                const domErr = new DOMException('User aborted request', 'AbortError')
                reject(domErr)
              })
            }
          })
      )

      const requestPromise = api.get('/api/cancellable', { signal: controller.signal })
      controller.abort()

      await expect(requestPromise).rejects.toThrowError(/aborted/)
    })

    it('cleans up timeout timer on prompt successful response', async () => {
      const clearTimeoutSpy = vi.spyOn(globalThis, 'clearTimeout')

      globalThis.fetch = vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ ok: true }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      )

      const res = await api.get('/api/fast', { timeoutMs: 5000 })
      expect(res).toEqual({ ok: true })
      expect(clearTimeoutSpy).toHaveBeenCalled()
    })

    it('does not set timeout when timeoutMs is 0', async () => {
      const setTimeoutSpy = vi.spyOn(globalThis, 'setTimeout')

      globalThis.fetch = vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ infinite: true }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      )

      const res = await api.get('/api/stream', { timeoutMs: 0 })
      expect(res).toEqual({ infinite: true })
      // No timeout timer scheduled for timeoutMs = 0
      expect(setTimeoutSpy).not.toHaveBeenCalled()
    })

    it('passes custom headers when mixed with timeout options', async () => {
      let capturedHeaders: Headers | null = null
      globalThis.fetch = vi.fn().mockImplementation(async (_url, init) => {
        capturedHeaders = init?.headers as Headers
        return new Response(JSON.stringify({ ok: true }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      })

      await api.get('/api/custom-headers', {
        headers: { 'X-Custom-Token': 'secret-123' },
        timeoutMs: 3000,
      })

      expect(capturedHeaders).not.toBeNull()
      expect(capturedHeaders!.get('X-Custom-Token')).toBe('secret-123')
      expect(capturedHeaders!.get('X-Dashboard-Request')).toBe('1')
    })
  })

  describe('downloadBlob (FINDING-FE-29)', () => {
    it('fetches blob with X-Dashboard-Request header, triggers download, and cleans up object URL', async () => {
      const mockCreateObjectURL = vi.fn().mockReturnValue('blob:http://localhost/test-uuid')
      const mockRevokeObjectURL = vi.fn()
      window.URL.createObjectURL = mockCreateObjectURL
      window.URL.revokeObjectURL = mockRevokeObjectURL

      const clickSpy = vi.fn()
      const appendChildSpy = vi.spyOn(document.body, 'appendChild')
      const removeChildSpy = vi.spyOn(document.body, 'removeChild')
      const origCreateElement = document.createElement.bind(document)
      const createElementSpy = vi.spyOn(document, 'createElement').mockImplementation((tagName: string) => {
        const el = origCreateElement(tagName)
        if (tagName === 'a') {
          el.click = clickSpy
        }
        return el
      })

      let capturedHeaders: Headers | null = null
      globalThis.fetch = vi.fn().mockImplementation(async (_url, init) => {
        capturedHeaders = init?.headers as Headers
        return new Response(new Blob(['audit-data-line-1\naudit-data-line-2']), {
          status: 200,
          headers: { 'Content-Type': 'application/x-ndjson' },
        })
      })

      await api.downloadBlob('/api/audit/export?format=jsonl', 'audit.jsonl')

      expect(capturedHeaders).not.toBeNull()
      expect(capturedHeaders!.get('X-Dashboard-Request')).toBe('1')
      expect(mockCreateObjectURL).toHaveBeenCalled()
      expect(clickSpy).toHaveBeenCalled()
      expect(mockRevokeObjectURL).toHaveBeenCalledWith('blob:http://localhost/test-uuid')
      expect(appendChildSpy).toHaveBeenCalled()
      expect(removeChildSpy).toHaveBeenCalled()

      createElementSpy.mockRestore()
    })

    it('throws ApiError on HTTP failure during blob download', async () => {
      globalThis.fetch = vi.fn().mockImplementation(async () => {
        return new Response(JSON.stringify({ error: 'Audit export disabled' }), {
          status: 403,
          headers: { 'Content-Type': 'application/json' },
        })
      })

      await expect(
        api.downloadBlob('/api/audit/export?format=jsonl', 'audit.jsonl')
      ).rejects.toThrow(ApiError)

      try {
        await api.downloadBlob('/api/audit/export?format=jsonl', 'audit.jsonl')
      } catch (err: any) {
        expect(err.status).toBe(403)
        expect(err.message).toBe('Audit export disabled')
      }
    })
  })

  describe('FormData and body serialization (FINDING-FE-11)', () => {
    it('passes FormData directly without JSON.stringify and omits application/json Content-Type', async () => {
      let capturedBody: any = null
      let capturedHeaders: Headers | null = null

      globalThis.fetch = vi.fn().mockImplementation(async (_url, init) => {
        capturedBody = init?.body
        capturedHeaders = init?.headers as Headers
        return new Response(JSON.stringify({ status: 'ok', file: 'test.txt' }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      })

      const formData = new FormData()
      formData.append('remote', 'gdrive')
      formData.append('path', 'docs')

      const res = await api.post('/api/explorer/upload', formData)

      expect(res).toEqual({ status: 'ok', file: 'test.txt' })
      expect(capturedBody).toBe(formData)
      expect(capturedHeaders!.get('X-Dashboard-Request')).toBe('1')
      expect(capturedHeaders!.has('Content-Type')).toBe(false)
    })

    it('stringifies regular JS objects and sets application/json Content-Type', async () => {
      let capturedBody: any = null
      let capturedHeaders: Headers | null = null

      globalThis.fetch = vi.fn().mockImplementation(async (_url, init) => {
        capturedBody = init?.body
        capturedHeaders = init?.headers as Headers
        return new Response(JSON.stringify({ status: 'ok' }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      })

      const payload = { remote: 'gdrive', path: 'docs' }
      const res = await api.post('/api/explorer/mkdir', payload)

      expect(res).toEqual({ status: 'ok' })
      expect(capturedBody).toBe(JSON.stringify(payload))
      expect(capturedHeaders!.get('Content-Type')).toBe('application/json')
    })
  })
})
