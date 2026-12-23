<script setup lang="ts">
import { ref } from 'vue'
import { api } from '../../api/client'

const exportPass = ref('')
const exportConfirm = ref('')
const exporting = ref(false)
const exportErr = ref<string | null>(null)
const exportOk = ref<string | null>(null)

const restorePass = ref('')
const restoreFile = ref<File | null>(null)
const restoring = ref(false)
const restoreErr = ref<string | null>(null)
const restoreOk = ref<string | null>(null)

const MAX_ARCHIVE_BYTES = 128 * 1024 * 1024

function bytesToBase64(bytes: Uint8Array): string {
  const chunkSize = 0x8000
  const chunks: string[] = []
  for (let i = 0; i < bytes.length; i += chunkSize) {
    chunks.push(String.fromCharCode(...bytes.subarray(i, i + chunkSize)))
  }
  return btoa(chunks.join(''))
}

async function handleExport() {
  exportErr.value = null
  exportOk.value = null
  if (exportPass.value.length < 12) {
    exportErr.value = 'Passphrase must be at least 12 characters.'
    return
  }
  if (exportPass.value !== exportConfirm.value) {
    exportErr.value = 'Passphrases do not match.'
    return
  }
  exporting.value = true
  try {
    const res = await fetch('/api/backup/export', {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-Dashboard-Request': '1',
      },
      body: JSON.stringify({ passphrase: exportPass.value }),
    })
    if (!res.ok) {
      const b = await res.json().catch(() => ({ error: res.statusText }))
      throw new Error(b.error || 'Backup export failed.')
    }
    const url = URL.createObjectURL(await res.blob())
    const a = document.createElement('a')
    a.href = url
    const m = (res.headers.get('Content-Disposition') || '').match(/filename="([^"]+)"/)
    a.download = m ? m[1] : 'bisync-backup.bhub'
    document.body.appendChild(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
    exportOk.value = `Backup downloaded (${a.download}).`
    exportPass.value = ''
    exportConfirm.value = ''
  } catch (e: any) {
    exportErr.value = e?.message || 'Backup export failed.'
  } finally {
    exporting.value = false
  }
}

function onFile(ev: Event) {
  restoreFile.value = (ev.target as HTMLInputElement).files?.[0] || null
  restoreErr.value = null
  restoreOk.value = null
}

async function handleRestore() {
  restoreErr.value = null
  restoreOk.value = null
  if (!restoreFile.value) {
    restoreErr.value = 'Select a .bhub backup file.'
    return
  }
  if (restoreFile.value.size > MAX_ARCHIVE_BYTES) {
    restoreErr.value = `Backup file exceeds maximum size (${MAX_ARCHIVE_BYTES} bytes).`
    return
  }
  if (!restorePass.value) {
    restoreErr.value = 'Enter the backup passphrase.'
    return
  }
  restoring.value = true
  try {
    const bytes = new Uint8Array(await restoreFile.value.arrayBuffer())
    const res = await api.post('/api/backup/restore', { passphrase: restorePass.value, archive_b64: bytesToBase64(bytes) })
    restoreOk.value = `Restored ${res?.restored_files?.length ?? 0} file(s). Snapshot saved.`
    restorePass.value = ''
    restoreFile.value = null
  } catch (e: any) {
    restoreErr.value = e?.message || 'Backup restore failed.'
  } finally {
    restoring.value = false
  }
}
</script>

<template>
  <div class="space-y-4">
    <div class="p-4 bg-carbon-surface border border-carbon-border rounded-xl space-y-1">
      <h4 class="text-xs font-bold text-white">Encrypted Backup & Restore</h4>
      <p class="text-[11px] text-slate-400">
        AES-256-GCM + Argon2id archive (<code class="text-sky-300">.bhub</code>) covering
        <code>profiles.json</code>, <code>bisync.env</code>, <code>rc-secrets.env</code>, and <code>audit.db</code>.
      </p>
    </div>

    <div class="p-4 bg-carbon-surface border border-carbon-border rounded-xl space-y-3">
      <h5 class="text-xs font-bold text-white">Export Encrypted Backup</h5>
      <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
        <input v-model="exportPass" type="password" placeholder="Passphrase (min 12 chars)" data-testid="backup-export-passphrase" class="px-3 py-2 rounded-lg bg-carbon-canvas border border-carbon-border text-white text-xs" />
        <input v-model="exportConfirm" type="password" placeholder="Confirm passphrase" data-testid="backup-export-confirm" class="px-3 py-2 rounded-lg bg-carbon-canvas border border-carbon-border text-white text-xs" />
      </div>
      <div v-if="exportErr" class="text-[11px] text-rose-300" role="alert">{{ exportErr }}</div>
      <div v-if="exportOk" class="text-[11px] text-emerald-300">{{ exportOk }}</div>
      <button type="button" :disabled="exporting" data-testid="backup-export-btn" @click="handleExport" class="px-3.5 py-2 rounded-lg bg-electric-blue hover:bg-sky-400 text-black text-xs font-bold cursor-pointer disabled:opacity-50">
        {{ exporting ? 'Encrypting...' : 'Download Encrypted Backup' }}
      </button>
    </div>

    <div class="p-4 bg-carbon-surface border border-amber-500/30 rounded-xl space-y-3">
      <h5 class="text-xs font-bold text-white">Restore from Encrypted Backup</h5>
      <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
        <input type="file" accept=".bhub,application/octet-stream" data-testid="backup-restore-file" @change="onFile" class="px-3 py-1.5 rounded-lg bg-carbon-canvas border border-carbon-border text-slate-300 text-xs" />
        <input v-model="restorePass" type="password" placeholder="Backup passphrase" data-testid="backup-restore-passphrase" class="px-3 py-2 rounded-lg bg-carbon-canvas border border-carbon-border text-white text-xs" />
      </div>
      <div v-if="restoreErr" class="text-[11px] text-rose-300" role="alert">{{ restoreErr }}</div>
      <div v-if="restoreOk" class="text-[11px] text-emerald-300">{{ restoreOk }}</div>
      <button type="button" :disabled="restoring" data-testid="backup-restore-btn" @click="handleRestore" class="px-3.5 py-2 rounded-lg bg-amber-500 hover:bg-amber-400 text-slate-950 text-xs font-bold cursor-pointer disabled:opacity-50">
        {{ restoring ? 'Restoring...' : 'Verify & Restore Backup' }}
      </button>
    </div>
  </div>
</template>
