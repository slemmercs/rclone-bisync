<template>
  <div class="space-y-5">
    <!-- Card 1: Notification Engine -->
    <div class="p-4 bg-carbon-surface border border-carbon-border rounded-xl space-y-3">
      <div>
        <h4 class="text-xs font-bold text-white">Desktop & System Notification Engine</h4>
        <p class="text-[11px] text-slate-400 mt-0.5">Desktop notification parameters and throttle intervals.</p>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-3 gap-3.5 pt-1">
        <div class="sm:col-span-1">
          <label class="block text-xs font-semibold text-slate-300 mb-1">Application Name</label>
          <input
            type="text"
            v-model="form.app_name"
            placeholder="Rclone Bisync"
            class="w-full bg-carbon-canvas border border-carbon-border rounded-lg px-3 py-1.5 text-xs text-white font-mono focus:outline-none focus:border-electric-blue"
          />
        </div>

        <div>
          <label class="block text-xs font-semibold text-slate-300 mb-1">Success Alert (min)</label>
          <input
            type="number"
            v-model.number="form.success_interval_min"
            min="0"
            max="1440"
            class="w-full bg-carbon-canvas border border-carbon-border rounded-lg px-3 py-1.5 text-xs text-white font-mono focus:outline-none focus:border-electric-blue"
          />
        </div>

        <div>
          <label class="block text-xs font-semibold text-slate-300 mb-1">Error Repeat (hrs)</label>
          <input
            type="number"
            v-model.number="form.error_repeat_hours"
            min="0.1"
            max="72"
            step="0.5"
            class="w-full bg-carbon-canvas border border-carbon-border rounded-lg px-3 py-1.5 text-xs text-white font-mono focus:outline-none focus:border-electric-blue"
          />
        </div>
      </div>
    </div>

    <!-- Card 2: External Endpoints -->
    <div class="p-4 bg-carbon-surface border border-carbon-border rounded-xl space-y-3">
      <div class="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h4 class="text-xs font-bold text-white">Webhook & Apprise-Compatible Alerting</h4>
          <p class="text-[11px] text-slate-400 mt-0.5">Dispatch FSM events via Apprise API or custom HTTP POST webhooks.</p>
        </div>
        <button
          type="button"
          data-testid="send-test-notification"
          :disabled="testingWebhook || !form.webhook_url"
          @click="sendTestNotification"
          class="px-3 py-1.5 rounded-lg text-xs font-semibold border transition-colors cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed bg-carbon-canvas border-electric-blue/50 text-electric-blue hover:bg-electric-blue/10 flex items-center gap-1.5"
        >
          <i :class="testingWebhook ? 'pi pi-spin pi-spinner' : 'pi pi-send'" class="text-[11px]"></i>
          <span>{{ testingWebhook ? 'Sending...' : 'Send Test Notification' }}</span>
        </button>
      </div>

      <div
        v-if="testResult"
        data-testid="test-notification-result"
        class="text-[11px] px-3 py-2 rounded-lg border"
        :class="testResult.ok
          ? 'bg-emerald-950/50 border-emerald-700/70 text-emerald-200'
          : 'bg-red-950/50 border-red-700/70 text-red-200'"
      >
        {{ testResult.message }}
      </div>

      <div class="space-y-3 pt-1">
        <label class="flex items-center gap-2.5 cursor-pointer p-2.5 rounded-lg bg-carbon-canvas border border-carbon-border">
          <input
            type="checkbox"
            data-testid="webhook-alerts-enabled"
            v-model="formFeatures.webhook_alerts"
            class="rounded bg-carbon-surface border-carbon-border text-electric-blue"
          />
          <div>
            <span class="text-xs font-semibold text-slate-200 block">Enable External Webhook Alerts</span>
            <span class="text-[10px] text-slate-500">Master switch for dispatching sync & pre-flight alerts to the webhook endpoint below.</span>
          </div>
        </label>

        <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
          <div>
            <label class="block text-xs font-semibold text-slate-300 mb-1">Provider Mode</label>
            <select
              v-model="form.webhook_mode"
              class="w-full bg-carbon-canvas border border-carbon-border rounded-lg px-3 py-1.5 text-xs text-white font-mono focus:outline-none focus:border-electric-blue"
            >
              <option value="apprise">Apprise API (Default)</option>
              <option value="custom">Custom HTTP POST</option>
            </select>
          </div>
          <div>
            <label class="block text-xs font-semibold text-slate-300 mb-1">Timeout (sec)</label>
            <input
              type="number"
              v-model.number="form.webhook_timeout_sec"
              min="1"
              max="30"
              class="w-full bg-carbon-canvas border border-carbon-border rounded-lg px-3 py-1.5 text-xs text-white font-mono focus:outline-none focus:border-electric-blue"
            />
          </div>
          <div v-if="(form.webhook_mode || 'apprise') === 'apprise'">
            <label class="block text-xs font-semibold text-slate-300 mb-1">Format</label>
            <select
              v-model="form.webhook_format"
              class="w-full bg-carbon-canvas border border-carbon-border rounded-lg px-3 py-1.5 text-xs text-white font-mono focus:outline-none focus:border-electric-blue"
            >
              <option value="text">text</option>
              <option value="markdown">markdown</option>
              <option value="html">html</option>
            </select>
          </div>
        </div>

        <div>
          <label class="block text-xs font-semibold text-slate-300 mb-1">Alert Webhook / Apprise Endpoint URL</label>
          <input
            type="url"
            v-model="form.webhook_url"
            placeholder="http://127.0.0.1:8000/notify/bisync or https://ntfy.sh/..."
            class="w-full bg-carbon-canvas border border-carbon-border rounded-lg px-3 py-1.5 text-xs text-white font-mono focus:outline-none focus:border-electric-blue"
          />
          <span class="text-[10px] text-slate-500 mt-1 block">Loopback and LAN URLs are permitted for self-hosted Apprise/ntfy instances. Stored secrets are masked on reload.</span>
        </div>

        <template v-if="(form.webhook_mode || 'apprise') === 'apprise'">
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label class="block text-xs font-semibold text-slate-300 mb-1">Apprise Tag (optional)</label>
              <input
                type="text"
                v-model="form.webhook_tag"
                placeholder="bisync"
                class="w-full bg-carbon-canvas border border-carbon-border rounded-lg px-3 py-1.5 text-xs text-white font-mono focus:outline-none focus:border-electric-blue"
              />
            </div>
            <div>
              <label class="block text-xs font-semibold text-slate-300 mb-1">Stateless Apprise URLs (optional)</label>
              <input
                type="text"
                v-model="form.webhook_urls"
                placeholder="discord://..., tgram://..."
                class="w-full bg-carbon-canvas border border-carbon-border rounded-lg px-3 py-1.5 text-xs text-white font-mono focus:outline-none focus:border-electric-blue"
              />
            </div>
          </div>
        </template>

        <template v-else>
          <div>
            <label class="block text-xs font-semibold text-slate-300 mb-1">Custom JSON Payload Template (optional)</label>
            <textarea
              v-model="form.webhook_template"
              rows="3"
              placeholder='{"event":"{{.Event}}","severity":"{{.Severity}}","title":"{{.Title}}","message":"{{.Message}}","profile":"{{.ProfileName}}"}'
              class="w-full bg-carbon-canvas border border-carbon-border rounded-lg px-3 py-1.5 text-xs text-white font-mono focus:outline-none focus:border-electric-blue"
            ></textarea>
            <span class="text-[10px] text-slate-500 mt-1 block">Variables are JSON-escaped automatically: Event, Severity, Title, Message, ProfileID, ProfileName, RunID, Timestamp, Stats.</span>
          </div>
        </template>

        <div>
          <label class="block text-xs font-semibold text-slate-300 mb-1">Custom HTTP Headers JSON (optional)</label>
          <input
            type="text"
            v-model="form.webhook_headers"
            placeholder='{"Authorization": "Basic ..."}'
            class="w-full bg-carbon-canvas border border-carbon-border rounded-lg px-3 py-1.5 text-xs text-white font-mono focus:outline-none focus:border-electric-blue"
          />
        </div>

        <div class="pt-2 border-t border-carbon-border/60">
          <div class="flex items-center justify-between mb-1">
            <label class="text-xs font-semibold text-slate-300">Watchdog Heartbeat Ping URL</label>
            <span class="text-[10px] text-slate-500 font-mono">Timeout: {{ form.watchdog_timeout_sec || 5 }}s</span>
          </div>
          <input
            type="url"
            v-model="form.watchdog_ping_url"
            placeholder="https://nosnch.in/... or https://hc-ping.com/..."
            class="w-full bg-carbon-canvas border border-carbon-border rounded-lg px-3 py-1.5 text-xs text-white font-mono focus:outline-none focus:border-electric-blue"
          />
          <span class="text-[10px] text-slate-500 mt-1 block">GET ping dispatched following every successfully completed scheduled cycle.</span>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { api } from '../../api/client'
import type { ConfigNotificationSettings, ConfigFeatureSettings } from '../../types/models'

const form = defineModel<ConfigNotificationSettings>({ required: true })
const formFeatures = defineModel<ConfigFeatureSettings>('formFeatures', { required: true })

const testingWebhook = ref(false)
const testResult = ref<{ ok: boolean; message: string } | null>(null)

async function sendTestNotification() {
  testingWebhook.value = true
  testResult.value = null
  try {
    const res = await api.post<{ ok: boolean; message: string }>('/api/notifications/test', {
      webhook_url: form.value.webhook_url,
      webhook_timeout_sec: form.value.webhook_timeout_sec,
      webhook_mode: form.value.webhook_mode || 'apprise',
      webhook_urls: form.value.webhook_urls,
      webhook_tag: form.value.webhook_tag,
      webhook_format: form.value.webhook_format || 'text',
      webhook_headers: form.value.webhook_headers,
      webhook_template: form.value.webhook_template,
    })
    testResult.value = {
      ok: !!res?.ok,
      message: res?.message || 'Test notification delivered successfully.',
    }
  } catch (e: any) {
    testResult.value = {
      ok: false,
      message: e?.message || 'Test notification failed.',
    }
  } finally {
    testingWebhook.value = false
  }
}
</script>
