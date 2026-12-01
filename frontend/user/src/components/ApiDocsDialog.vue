<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { BookOpen, Check, Copy, X } from 'lucide-vue-next'
import { apiCredentialAPI } from '../api'

interface ApiDocsEndpoint {
  path: string
  key: string
  params: string[]
  response: string
  legacy?: boolean
}

interface ApiDocsPayload {
  protocol: string
  base_path: string
  method: string
  content_type: string
  sign: { algorithm: string; params: string[] }
  endpoints: ApiDocsEndpoint[]
}

const props = defineProps<{
  visible: boolean
  apiKey?: string
}>()

const emit = defineEmits<{
  'update:visible': [value: boolean]
}>()

const { t } = useI18n()

const activeTab = ref<'config' | 'sign' | 'endpoints' | 'examples'>('config')
const docs = ref<ApiDocsPayload | null>(null)
const loading = ref(false)
const errorMessage = ref('')
const copiedKey = ref('')

const tabs = [
  { key: 'config' as const, label: 'personalCenter.apiDocs.tabs.config' },
  { key: 'sign' as const, label: 'personalCenter.apiDocs.tabs.sign' },
  { key: 'endpoints' as const, label: 'personalCenter.apiDocs.tabs.endpoints' },
  { key: 'examples' as const, label: 'personalCenter.apiDocs.tabs.examples' },
]

const origin = computed(() => (typeof window !== 'undefined' ? window.location.origin : ''))

// 异次元后台要填的是站点域名：客户端会自己追加 /shared/…
// 自行开发直连时用的前缀才是 origin + /shared。
const requestBase = computed(() => {
  if (!docs.value) return origin.value
  return `${origin.value}${docs.value.base_path}`
})

const secretHint = computed(() => t('personalCenter.apiDocs.merchantSecretHint'))

const loadDocs = async () => {
  loading.value = true
  errorMessage.value = ''
  try {
    const response = await apiCredentialAPI.getDocs()
    docs.value = response.data.data
  } catch (err: any) {
    errorMessage.value = err?.message || t('personalCenter.apiDocs.loadFailed')
  } finally {
    loading.value = false
  }
}

const close = () => {
  emit('update:visible', false)
}

const copyText = async (key: string, text: string) => {
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    copiedKey.value = key
    window.setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = ''
    }, 1500)
  } catch {
    // 剪贴板不可用时静默失败，文本仍可手动选中复制
  }
}

const endpointTitle = (key: string) => t(`personalCenter.apiDocs.endpoint.${key}`)

const curlExample = computed(() => {
  const host = t('personalCenter.apiDocs.curlExampleHost')
  const url = requestBase.value ? `${requestBase.value}/commodity/items` : `<${host}>/shared/commodity/items`
  return `curl -X POST '${url}' \\
  -d 'app_id=YOUR_APP_ID' \\
  -d 'sign=YOUR_SIGN'`
})

const signExample = computed(() => {
  return `app_id=123&code=456&num=1&key=YOUR_APP_SECRET\n\n# ${t('personalCenter.apiDocs.signExampleNote')}`
})

const handleKeydown = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && props.visible) close()
}

watch(
  () => props.visible,
  (visible) => {
    if (visible) {
      activeTab.value = 'config'
      copiedKey.value = ''
      if (!docs.value && !loading.value) void loadDocs()
    }
  },
)

onMounted(() => window.addEventListener('keydown', handleKeydown))
onBeforeUnmount(() => window.removeEventListener('keydown', handleKeydown))
</script>

<template>
  <Teleport to="body">
    <Transition name="api-docs-fade">
      <div
        v-if="visible"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4 backdrop-blur-sm"
        role="dialog"
        aria-modal="true"
        @click.self="close"
      >
        <div class="flex max-h-[86vh] w-full max-w-3xl flex-col overflow-hidden rounded-2xl border bg-card shadow-2xl">
          <div class="flex shrink-0 items-start justify-between gap-4 border-b px-6 py-5">
            <div class="flex items-start gap-3">
              <div class="mt-0.5 flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-info/10 text-info">
                <BookOpen class="h-5 w-5" />
              </div>
              <div>
                <h2 class="text-lg font-semibold text-foreground">{{ t('personalCenter.apiDocs.title') }}</h2>
                <p class="mt-1 text-xs text-muted-foreground">
                  {{ docs?.protocol || 'acg-faka' }} · {{ t('personalCenter.apiDocs.subtitle') }}
                </p>
              </div>
            </div>
            <button
              type="button"
              class="rounded-lg p-1.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
              :aria-label="t('personalCenter.apiDocs.close')"
              @click="close"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <div class="flex shrink-0 gap-1 overflow-x-auto border-b px-4">
            <button
              v-for="tab in tabs"
              :key="tab.key"
              type="button"
              class="flex-1 whitespace-nowrap border-b-2 px-3 py-3 text-center text-sm transition-colors"
              :class="activeTab === tab.key
                ? 'border-primary font-medium text-primary'
                : 'border-transparent text-muted-foreground hover:text-foreground'"
              @click="activeTab = tab.key"
            >
              {{ t(tab.label) }}
            </button>
          </div>

          <div class="min-h-0 flex-1 overflow-y-auto px-6 py-5">
            <div v-if="loading" class="space-y-3">
              <div v-for="idx in 4" :key="idx" class="h-10 animate-pulse rounded-lg bg-muted"></div>
            </div>

            <div v-else-if="errorMessage" class="rounded-xl border border-dashed p-5 text-center">
              <p class="text-sm text-muted-foreground">{{ errorMessage }}</p>
              <button type="button" class="mt-3 text-sm font-medium text-primary hover:underline" @click="loadDocs">
                {{ t('personalCenter.apiDocs.retry') }}
              </button>
            </div>

            <template v-else-if="docs">
              <!-- 接入配置 -->
              <section v-show="activeTab === 'config'" class="space-y-4">
                <div>
                  <h3 class="text-sm font-semibold text-foreground">{{ t('personalCenter.apiDocs.configTitle') }}</h3>
                  <p class="mt-1 text-xs leading-relaxed text-muted-foreground">{{ t('personalCenter.apiDocs.configDesc') }}</p>
                </div>

                <div class="overflow-hidden rounded-xl border">
                  <div
                    v-for="(row, idx) in [
                      { key: 'fillAddress', label: 'personalCenter.apiDocs.baseUrl', value: origin, copyable: true, hint: 'personalCenter.apiDocs.baseUrlHint' },
                      { key: 'requestBase', label: 'personalCenter.apiDocs.requestBase', value: requestBase, copyable: true, hint: 'personalCenter.apiDocs.requestBaseHint' },
                      { key: 'merchantId', label: 'personalCenter.apiDocs.merchantId', value: apiKey || 'YOUR_APP_ID', copyable: !!apiKey, hint: 'personalCenter.apiDocs.merchantIdHint' },
                      { key: 'merchantSecret', label: 'personalCenter.apiDocs.merchantSecret', value: secretHint, copyable: false },
                      { key: 'method', label: 'personalCenter.apiDocs.requestMethod', value: docs.method, copyable: false },
                      { key: 'contentType', label: 'personalCenter.apiDocs.contentType', value: docs.content_type, copyable: false },
                    ]"
                    :key="row.key"
                    class="flex items-start justify-between gap-4 px-4 py-3"
                    :class="idx > 0 ? 'border-t' : ''"
                  >
                    <div class="min-w-0">
                      <div class="text-xs font-medium text-muted-foreground">{{ t(row.label) }}</div>
                      <div
                        class="mt-1 break-all font-mono text-sm text-foreground"
                        :class="row.key === 'merchantSecret' ? 'font-sans text-xs text-muted-foreground' : ''"
                      >
                        {{ row.value }}
                      </div>
                      <div v-if="row.hint" class="mt-0.5 text-[11px] text-muted-foreground">{{ t(row.hint) }}</div>
                    </div>
                    <button
                      v-if="row.copyable"
                      type="button"
                      class="shrink-0 rounded-lg border p-1.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                      :aria-label="t('personalCenter.apiDocs.copy')"
                      @click="copyText(row.key, String(row.value))"
                    >
                      <Check v-if="copiedKey === row.key" class="h-3.5 w-3.5 text-success" />
                      <Copy v-else class="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>

                <p class="rounded-lg bg-info/10 px-3 py-2 text-xs leading-relaxed text-info/90">
                  {{ t('personalCenter.apiDocs.configNote') }}
                </p>
              </section>

              <!-- 请求签名 -->
              <section v-show="activeTab === 'sign'" class="space-y-4">
                <h3 class="text-sm font-semibold text-foreground">{{ t('personalCenter.apiDocs.signTitle') }}</h3>
                <p class="text-xs leading-relaxed text-muted-foreground">{{ t('personalCenter.apiDocs.signDesc') }}</p>
                <p class="rounded-lg bg-secondary/60 px-3 py-2 text-xs leading-relaxed text-muted-foreground">
                  {{ t('personalCenter.apiDocs.signRule') }}
                </p>
                <p class="rounded-lg bg-secondary/60 px-3 py-2 text-xs leading-relaxed text-muted-foreground">
                  {{ t('personalCenter.apiDocs.responseRule') }}
                </p>
                <pre class="overflow-x-auto rounded-xl bg-foreground/95 px-4 py-3 text-xs leading-relaxed text-background"><code>{{ signExample }}</code></pre>
              </section>

              <!-- 接口一览 -->
              <section v-show="activeTab === 'endpoints'" class="space-y-4">
                <div>
                  <h3 class="text-sm font-semibold text-foreground">{{ t('personalCenter.apiDocs.endpointsTitle') }}</h3>
                  <p class="mt-1 text-xs text-muted-foreground">{{ t('personalCenter.apiDocs.endpointsDesc') }}</p>
                </div>
                <div class="overflow-hidden rounded-xl border">
                  <div
                    v-for="(endpoint, idx) in docs.endpoints"
                    :key="endpoint.path"
                    class="px-4 py-3"
                    :class="idx > 0 ? 'border-t' : ''"
                  >
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="rounded bg-primary/10 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-primary">{{ docs.method }}</span>
                      <code class="font-mono text-xs text-foreground">{{ endpoint.path }}</code>
                      <span
                        v-if="endpoint.legacy"
                        class="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground"
                      >{{ t('personalCenter.apiDocs.legacy') }}</span>
                    </div>
                    <div class="mt-1 flex flex-wrap items-center gap-2">
                      <span class="text-xs text-muted-foreground">{{ endpointTitle(endpoint.key) }}</span>
                      <template v-if="(endpoint.params || []).length">
                        <code
                          v-for="param in (endpoint.params || [])"
                          :key="param"
                          class="rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground"
                        >{{ param }}</code>
                      </template>
                      <span v-else class="text-[11px] text-muted-foreground/70">{{ t('personalCenter.apiDocs.noParams') }}</span>
                    </div>
                    <div v-if="endpoint.response" class="mt-1 flex flex-wrap items-center gap-2">
                      <span class="text-[11px] text-muted-foreground/70">{{ t('personalCenter.apiDocs.response') }}</span>
                      <code class="rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">{{ endpoint.response }}</code>
                    </div>
                  </div>
                </div>

                <div class="space-y-1.5 rounded-xl bg-secondary/60 px-3 py-2 text-xs leading-relaxed text-muted-foreground">
                  <p>{{ t('personalCenter.apiDocs.paramsHint') }}</p>
                  <p>{{ t('personalCenter.apiDocs.retryHint') }}</p>
                </div>
              </section>

              <!-- 调用示例 -->
              <section v-show="activeTab === 'examples'" class="space-y-4">
                <div>
                  <h3 class="text-sm font-semibold text-foreground">{{ t('personalCenter.apiDocs.examplesTitle') }}</h3>
                  <p class="mt-1 text-xs text-muted-foreground">{{ t('personalCenter.apiDocs.examplesDesc') }}</p>
                </div>
                <pre class="overflow-x-auto rounded-xl bg-foreground/95 px-4 py-3 text-xs leading-relaxed text-background"><code>{{ curlExample }}</code></pre>
              </section>
            </template>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.api-docs-fade-enter-active,
.api-docs-fade-leave-active {
  transition: opacity 0.18s ease;
}

.api-docs-fade-enter-from,
.api-docs-fade-leave-to {
  opacity: 0;
}
</style>
