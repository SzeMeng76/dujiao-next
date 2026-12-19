<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { BookOpen, Check, Copy, ExternalLink, X } from 'lucide-vue-next'
import { apiCredentialAPI, type ApiProtocol } from '../api'

interface ApiDocsEndpoint {
  method?: string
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
  callback?: string
  sign: { algorithm: string; headers?: string[]; params: string[]; template?: string }
  endpoints: ApiDocsEndpoint[]
}

interface ConfigRow {
  key: string
  label: string
  value: string
  copyable: boolean
  mono: boolean
  hint?: string
}

const props = defineProps<{
  visible: boolean
  protocol: ApiProtocol
  apiKey?: string
  acgAppId?: string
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

// 两种协议的文档文案各一套，键名前缀不同，布局完全一致。
const ns = computed(() => (props.protocol === 'dujiao-next' ? 'dujiao' : 'acg'))
const docKey = (suffix: string) => `personalCenter.apiDocs.${ns.value}.${suffix}`

// 异次元后台要填的是站点域名：客户端会自己追加 /shared/…
// 自行开发直连时用的前缀才是 origin + base_path。
const requestBase = computed(() => {
  if (!docs.value) return origin.value
  return `${origin.value}${docs.value.base_path}`
})

const callbackBase = computed(() => {
  if (!docs.value?.callback) return ''
  return `${origin.value}${docs.value.callback}`
})

// 两套协议都有官方文档；站内文档只是摘要，细节以官方为准。
const OFFICIAL_DOCS: Record<ApiProtocol, string> = {
  'dujiao-next': 'https://dujiao-next.com/api/integration-open-api',
  'acg-faka': 'https://faka.wiki/zh-cn/dev/api.html',
}
const officialDocsUrl = computed(() => OFFICIAL_DOCS[props.protocol] || '')

const configRows = computed<ConfigRow[]>(() => {
  // acg-faka 入站使用独立的 ACG 商户 ID / 商户密钥，不复用 dujiao-next 的 API Key / Secret。
  const isAcg = props.protocol === 'acg-faka'
  const merchantID = isAcg ? props.acgAppId || '' : props.apiKey || ''
  const rows: ConfigRow[] = [
    { key: 'baseUrl', label: docKey('baseUrl'), value: origin.value, copyable: true, mono: true, hint: docKey('baseUrlHint') },
    { key: 'requestBase', label: docKey('requestBase'), value: requestBase.value, copyable: true, mono: true, hint: docKey('requestBaseHint') },
    {
      key: 'apiKey',
      label: docKey('apiKey'),
      value: merchantID || (isAcg ? 'YOUR_APP_ID' : 'YOUR_API_KEY'),
      copyable: !!merchantID,
      mono: true,
      hint: docKey('apiKeyHint'),
    },
    { key: 'apiSecret', label: docKey('apiSecret'), value: t(docKey('apiSecretHint')), copyable: false, mono: false },
  ]
  if (docs.value?.callback) {
    rows.push({ key: 'callback', label: docKey('callback'), value: callbackBase.value, copyable: true, mono: true, hint: docKey('callbackHint') })
  }
  return rows
})

const signExample = computed(() => {
  if (props.protocol === 'dujiao-next') {
    return [
      'GET',
      '/api/v1/upstream/products',
      '1735689600',
      'd41d8cd98f00b204e9800998ecf8427e',
      '',
      `# ${t(docKey('signExampleNote'))}`,
    ].join('\n')
  }
  return `app_id=123&code=456&num=1&key=YOUR_APP_SECRET\n\n# ${t(docKey('signExampleNote'))}`
})

const exampleCode = computed(() => {
  if (props.protocol === 'dujiao-next') {
    const base = requestBase.value || `<${t(docKey('curlHost'))}>/api/v1/upstream`
    return [
      'TS=$(date +%s)',
      `BODY_MD5=$(printf '%s' "" | openssl dgst -md5 | awk '{print $NF}')`,
      `SIGN=$(printf '%s\\n%s\\n%s\\n%s' "GET" "/api/v1/upstream/products" "$TS" "$BODY_MD5" \\`,
      `  | openssl dgst -sha256 -hmac "$API_SECRET" | awk '{print $NF}')`,
      '',
      `curl -X GET '${base}/products' \\`,
      '  -H "Dujiao-Next-Api-Key: $API_KEY" \\',
      '  -H "Dujiao-Next-Timestamp: $TS" \\',
      '  -H "Dujiao-Next-Signature: $SIGN"',
    ].join('\n')
  }
  const base = requestBase.value || `<${t(docKey('curlHost'))}>/shared`
  return `curl -X POST '${base}/commodity/items' \\
  -d 'app_id=YOUR_APP_ID' \\
  -d 'sign=YOUR_SIGN'`
})

const endpointMethod = (endpoint: ApiDocsEndpoint) => endpoint.method || docs.value?.method || 'POST'

const loadDocs = async () => {
  loading.value = true
  errorMessage.value = ''
  try {
    const response = await apiCredentialAPI.getDocs(props.protocol)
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

const handleKeydown = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && props.visible) close()
}

watch(
  () => [props.visible, props.protocol] as const,
  ([visible]) => {
    if (visible) {
      activeTab.value = 'config'
      copiedKey.value = ''
      // 切换协议时重新拉取，保证标题与端点清单跟当前协议一致
      void loadDocs()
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
                  {{ t(docKey('subtitle')) }}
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
                  <h3 class="text-sm font-semibold text-foreground">{{ t(docKey('configTitle')) }}</h3>
                  <p class="mt-1 text-xs leading-relaxed text-muted-foreground">{{ t(docKey('configDesc')) }}</p>
                </div>

                <div class="overflow-hidden rounded-xl border">
                  <div
                    v-for="(row, idx) in configRows"
                    :key="row.key"
                    class="flex items-start justify-between gap-4 px-4 py-3"
                    :class="idx > 0 ? 'border-t' : ''"
                  >
                    <div class="min-w-0">
                      <div class="text-xs font-medium text-muted-foreground">{{ t(row.label) }}</div>
                      <div
                        class="mt-1 break-all"
                        :class="row.mono ? 'font-mono text-sm text-foreground' : 'text-xs leading-relaxed text-muted-foreground'"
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
                  {{ t(docKey('configNote')) }}
                </p>

                <a
                  v-if="officialDocsUrl"
                  :href="officialDocsUrl"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex items-center gap-1.5 text-xs font-medium text-primary hover:underline"
                >
                  <ExternalLink class="h-3.5 w-3.5" />
                  {{ t(docKey('officialDocsLink')) }}
                </a>
              </section>

              <!-- 请求签名 -->
              <section v-show="activeTab === 'sign'" class="space-y-4">
                <h3 class="text-sm font-semibold text-foreground">{{ t('personalCenter.apiDocs.signTitle') }}</h3>
                <p class="text-xs leading-relaxed text-muted-foreground">{{ t(docKey('signDesc')) }}</p>
                <p class="whitespace-pre-line rounded-lg bg-secondary/60 px-3 py-2 text-xs leading-relaxed text-muted-foreground">
                  {{ t(docKey('signRule')) }}
                </p>
                <p class="rounded-lg bg-secondary/60 px-3 py-2 text-xs leading-relaxed text-muted-foreground">
                  {{ t(docKey('responseRule')) }}
                </p>
                <pre class="overflow-x-auto rounded-xl bg-foreground/95 px-4 py-3 text-xs leading-relaxed text-background"><code>{{ signExample }}</code></pre>
              </section>

              <!-- 接口一览 -->
              <section v-show="activeTab === 'endpoints'" class="space-y-4">
                <div>
                  <h3 class="text-sm font-semibold text-foreground">{{ t('personalCenter.apiDocs.endpointsTitle') }}</h3>
                  <p class="mt-1 text-xs text-muted-foreground">{{ t(docKey('endpointsDesc')) }}</p>
                </div>
                <div class="overflow-hidden rounded-xl border">
                  <div
                    v-for="(endpoint, idx) in docs.endpoints"
                    :key="endpoint.path"
                    class="px-4 py-3"
                    :class="idx > 0 ? 'border-t' : ''"
                  >
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="rounded bg-primary/10 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-primary">
                        {{ endpointMethod(endpoint) }}
                      </span>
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
                  <p>{{ t(docKey('paramsHint')) }}</p>
                  <p>{{ t(docKey('retryHint')) }}</p>
                </div>
              </section>

              <!-- 调用示例 -->
              <section v-show="activeTab === 'examples'" class="space-y-4">
                <div>
                  <h3 class="text-sm font-semibold text-foreground">{{ t('personalCenter.apiDocs.examplesTitle') }}</h3>
                  <p class="mt-1 text-xs text-muted-foreground">{{ t(docKey('examplesDesc')) }}</p>
                </div>
                <pre class="overflow-x-auto rounded-xl bg-foreground/95 px-4 py-3 text-xs leading-relaxed text-background"><code>{{ exampleCode }}</code></pre>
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
