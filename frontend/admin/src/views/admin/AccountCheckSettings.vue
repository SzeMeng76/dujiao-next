<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { notifyError, notifySuccess } from '@/utils/notify'

const { t } = useI18n()
const loading = ref(false)
const saving = ref(false)

const form = reactive({
  enabled: false,
  endpoint: '',
  origin: '',
  fetchlayer_api_key: '',
  timeout_seconds: 15,
  cache_ttl_seconds: 1800,
  require_purchase: true,
})

function clampInt(value: unknown, min: number, max: number, fallback: number): number {
  const parsed = Number(value)
  if (!Number.isFinite(parsed)) return fallback
  return Math.min(max, Math.max(min, Math.trunc(parsed)))
}

function apply(data: Record<string, unknown>) {
  form.enabled = Boolean(data.enabled)
  form.endpoint = String(data.endpoint ?? '')
  form.origin = String(data.origin ?? '')
  form.fetchlayer_api_key = String(data.fetchlayer_api_key ?? '')
  form.timeout_seconds = clampInt(data.timeout_seconds, 3, 60, 15)
  form.cache_ttl_seconds = clampInt(data.cache_ttl_seconds, 0, 86400, 1800)
  form.require_purchase = data.require_purchase !== false
}

async function fetchSettings() {
  loading.value = true
  try {
    const response = await adminAPI.getAccountCheckSettings()
    apply((response.data?.data ?? {}) as Record<string, unknown>)
  } catch {
    notifyError(t('admin.accountCheckSettings.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function save() {
  saving.value = true
  try {
    const payload = {
      enabled: form.enabled,
      endpoint: form.endpoint.trim(),
      origin: form.origin.trim(),
      fetchlayer_api_key: form.fetchlayer_api_key.trim(),
      timeout_seconds: clampInt(form.timeout_seconds, 3, 60, 15),
      cache_ttl_seconds: clampInt(form.cache_ttl_seconds, 0, 86400, 1800),
      require_purchase: form.require_purchase,
    }
    const response = await adminAPI.updateAccountCheckSettings(payload)
    const returned = response.data?.data
    apply(returned && typeof returned === 'object' ? (returned as Record<string, unknown>) : payload)
    notifySuccess(t('admin.accountCheckSettings.saveSuccess'))
  } catch {
    notifyError(t('admin.accountCheckSettings.saveFailed'))
  } finally {
    saving.value = false
  }
}

onMounted(fetchSettings)
</script>

<template>
  <div class="space-y-6">
    <div>
      <h1 class="text-2xl font-semibold">{{ t('admin.accountCheckSettings.title') }}</h1>
      <p class="mt-1 text-sm text-muted-foreground">{{ t('admin.accountCheckSettings.subtitle') }}</p>
    </div>

    <div class="rounded-xl border border-border bg-card">
      <div class="flex items-center gap-3 border-b border-border bg-muted/40 px-6 py-4">
        <Switch id="account-check-enabled" v-model="form.enabled" />
        <div>
          <Label for="account-check-enabled" class="text-sm font-medium">{{ t('admin.accountCheckSettings.enabled') }}</Label>
          <p class="text-xs text-muted-foreground">{{ t('admin.accountCheckSettings.enabledHint') }}</p>
        </div>
      </div>

      <div class="flex items-center gap-3 border-b border-border bg-muted/20 px-6 py-4">
        <Switch id="account-check-require-purchase" v-model="form.require_purchase" />
        <div>
          <Label for="account-check-require-purchase" class="text-sm font-medium">{{ t('admin.accountCheckSettings.requirePurchase') }}</Label>
          <p class="text-xs text-muted-foreground">{{ t('admin.accountCheckSettings.requirePurchaseHint') }}</p>
        </div>
      </div>

      <div class="space-y-6 p-6" :class="{ 'pointer-events-none opacity-60': loading }">
        <div class="space-y-2">
          <label class="text-xs font-medium text-muted-foreground">{{ t('admin.accountCheckSettings.endpoint') }}</label>
          <Input v-model="form.endpoint" type="url" placeholder="https://upstream.example/.../api/check" />
          <p class="text-xs text-muted-foreground">{{ t('admin.accountCheckSettings.endpointHint') }}</p>
        </div>

        <div class="space-y-2">
          <label class="text-xs font-medium text-muted-foreground">{{ t('admin.accountCheckSettings.origin') }}</label>
          <Input v-model="form.origin" type="url" placeholder="https://your-service.example" />
          <p class="text-xs text-muted-foreground">{{ t('admin.accountCheckSettings.originHint') }}</p>
        </div>

        <div class="space-y-2">
          <label class="text-xs font-medium text-muted-foreground">{{ t('admin.accountCheckSettings.fetchLayerKey') }}</label>
          <Input
            v-model="form.fetchlayer_api_key"
            type="password"
            autocomplete="off"
            spellcheck="false"
            :placeholder="t('admin.accountCheckSettings.fetchLayerKeyPlaceholder')"
          />
          <p class="text-xs text-muted-foreground">{{ t('admin.accountCheckSettings.fetchLayerKeyHint') }}</p>
        </div>

        <div class="grid grid-cols-1 gap-6 md:grid-cols-2">
          <div class="space-y-2">
            <label class="text-xs font-medium text-muted-foreground">{{ t('admin.accountCheckSettings.timeout') }}</label>
            <Input v-model.number="form.timeout_seconds" type="number" min="3" max="60" step="1" />
            <p class="text-xs text-muted-foreground">{{ t('admin.accountCheckSettings.timeoutHint') }}</p>
          </div>
          <div class="space-y-2">
            <label class="text-xs font-medium text-muted-foreground">{{ t('admin.accountCheckSettings.cacheTtl') }}</label>
            <Input v-model.number="form.cache_ttl_seconds" type="number" min="0" max="86400" step="1" />
            <p class="text-xs text-muted-foreground">{{ t('admin.accountCheckSettings.cacheTtlHint') }}</p>
          </div>
        </div>

        <div class="rounded-lg border border-border bg-muted/20 px-4 py-3 text-xs text-muted-foreground">
          {{ t('admin.accountCheckSettings.securityNote') }}
        </div>

        <div class="flex justify-end">
          <Button :disabled="saving || loading" @click="save">
            {{ saving ? t('admin.accountCheckSettings.saving') : t('admin.accountCheckSettings.save') }}
          </Button>
        </div>
      </div>
    </div>
  </div>
</template>
