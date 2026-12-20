<template>
  <div class="min-h-screen bg-background pb-20 pt-24 text-foreground">
    <div class="container mx-auto max-w-6xl px-4">
      <header class="mb-8 flex flex-wrap items-start justify-between gap-4">
        <div class="flex items-center gap-3">
          <span class="flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl bg-primary/10 text-primary">
            <SearchCheck class="h-6 w-6" aria-hidden="true" />
          </span>
          <div>
            <h1 class="text-[28px] font-bold leading-tight tracking-tight">{{ t('accountCheck.title') }}</h1>
            <p class="mt-1 text-sm text-muted-foreground">{{ t('accountCheck.subtitle') }}</p>
          </div>
        </div>
        <span class="inline-flex items-center gap-2 rounded-full border border-border bg-card px-3 py-1.5 text-xs text-muted-foreground" role="status">
          <span class="h-1.5 w-1.5 rounded-full" :class="serviceDotClass"></span>
          {{ serviceLabel }}
        </span>
      </header>

      <!-- 访问校验：未通过订单验证时只展示验证卡片 -->
      <section v-if="access === 'checking'" class="mx-auto flex max-w-xl items-center justify-center py-20 text-sm text-muted-foreground">
        <span class="mr-2 h-2 w-2 animate-pulse rounded-full bg-primary"></span>
        {{ t('accountCheck.gate.checking') }}
      </section>

      <section v-else-if="access === 'locked'" class="mx-auto max-w-xl">
        <div class="relative">
          <div class="pointer-events-none absolute -inset-4 rounded-[40px] bg-primary/5 blur-2xl" aria-hidden="true"></div>
          <div class="relative overflow-hidden rounded-3xl border border-border bg-card p-6 sm:p-8">
            <div class="flex items-start gap-3">
              <span class="flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl bg-primary/10 text-primary">
                <ShieldCheck class="h-6 w-6" aria-hidden="true" />
              </span>
              <div>
                <h2 class="text-lg font-semibold leading-tight">{{ t('accountCheck.gate.title') }}</h2>
                <p class="mt-1 text-sm leading-relaxed text-muted-foreground">{{ t('accountCheck.gate.subtitle') }}</p>
              </div>
            </div>

            <form class="mt-6 space-y-4" @submit.prevent="submitGate">
              <div class="space-y-1.5">
                <label class="text-xs font-medium text-muted-foreground" for="account-check-order-no">{{ t('accountCheck.gate.orderNo') }}</label>
                <input
                  id="account-check-order-no"
                  v-model="gateOrderNo"
                  type="text"
                  autocomplete="off"
                  spellcheck="false"
                  :placeholder="t('accountCheck.gate.orderNoPlaceholder')"
                  class="w-full rounded-2xl border border-border bg-background/60 px-4 py-3 font-mono text-[13px] outline-none transition-colors placeholder:text-muted-foreground/60 focus:border-primary/50"
                />
              </div>
              <div class="space-y-1.5">
                <label class="text-xs font-medium text-muted-foreground" for="account-check-email">{{ t('accountCheck.gate.email') }}</label>
                <input
                  id="account-check-email"
                  v-model="gateEmail"
                  type="email"
                  autocomplete="email"
                  :placeholder="t('accountCheck.gate.emailPlaceholder')"
                  class="w-full rounded-2xl border border-border bg-background/60 px-4 py-3 text-[13px] outline-none transition-colors placeholder:text-muted-foreground/60 focus:border-primary/50"
                />
              </div>

              <button
                type="submit"
                class="inline-flex w-full items-center justify-center gap-2 rounded-2xl bg-primary px-6 py-3 text-sm font-semibold text-primary-foreground transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
                :disabled="gateBusy"
              >
                <ShieldCheck class="h-4 w-4" aria-hidden="true" />
                {{ gateBusy ? t('accountCheck.gate.submitting') : t('accountCheck.gate.submit') }}
              </button>

              <p v-if="gateError" class="text-xs text-rose-500" role="alert">{{ gateError }}</p>
            </form>

            <div class="mt-6 rounded-2xl bg-secondary/50 px-4 py-3 text-xs leading-relaxed text-muted-foreground">
              <p>{{ t('accountCheck.gate.loggedInHint') }}</p>
              <router-link to="/guest/orders" class="mt-1 inline-flex items-center gap-1 text-primary hover:underline">
                {{ t('accountCheck.gate.findOrder') }}
              </router-link>
            </div>
          </div>
        </div>
      </section>

      <template v-else>
      <!-- 输入台：居中大卡片，检测开始后收起 -->
      <section v-if="phase === 'compose'" class="mx-auto max-w-3xl">
        <div class="relative">
          <div class="pointer-events-none absolute -inset-4 rounded-[40px] bg-primary/5 blur-2xl" aria-hidden="true"></div>
          <div class="relative rounded-3xl border border-border bg-card p-5 sm:p-6">
            <div class="flex flex-wrap gap-1.5 rounded-2xl bg-secondary/60 p-1.5">
              <button
                v-for="item in platformList"
                :key="item.key"
                type="button"
                class="inline-flex items-center gap-2 rounded-xl px-3 py-2 text-[13px] font-medium transition-colors"
                :class="platform === item.key
                  ? 'bg-card text-foreground shadow-sm'
                  : 'text-muted-foreground hover:text-foreground'"
                @click="selectPlatform(item.key)"
              >
                <AccountPlatformIcon :platform="item.key" />
                {{ item.label }}
              </button>
            </div>

            <p class="mt-3 text-[13px] leading-relaxed text-muted-foreground">{{ platformGuide }}</p>

            <textarea
              v-model="inputText"
              spellcheck="false"
              autocapitalize="off"
              autocomplete="off"
              :placeholder="t('accountCheck.placeholder')"
              class="mt-3 h-56 w-full resize-y rounded-2xl border border-border bg-background/60 p-4 font-mono text-[13px] leading-relaxed outline-none transition-colors placeholder:text-muted-foreground/60 focus:border-primary/50"
            ></textarea>

            <div class="mt-2 flex flex-wrap items-center justify-between gap-x-4 gap-y-1 text-xs text-muted-foreground">
              <span>{{ recognizedLabel }}</span>
              <div class="flex items-center gap-3">
                <button type="button" class="hover:text-foreground" @click="fillSample">{{ t('accountCheck.fillSample') }}</button>
                <button type="button" class="hover:text-foreground" @click="fileInput?.click()">{{ t('accountCheck.importFile') }}</button>
                <button type="button" class="hover:text-foreground disabled:opacity-50" :disabled="!inputText" @click="clearInput">{{ t('accountCheck.clear') }}</button>
              </div>
              <input ref="fileInput" type="file" accept=".txt,.json,text/plain,application/json" class="hidden" @change="onImport" />
            </div>

            <div class="mt-5 flex flex-wrap items-center justify-between gap-3">
              <p class="text-xs text-muted-foreground">{{ t('accountCheck.privacy') }}</p>
              <button
                type="button"
                class="inline-flex items-center gap-2 rounded-2xl bg-primary px-6 py-3 text-sm font-semibold text-primary-foreground transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
                :disabled="!canRun"
                @click="run(false)"
              >
                <Search class="h-4 w-4" aria-hidden="true" />
                {{ t('accountCheck.run') }}
              </button>
            </div>

            <p v-if="feedback" class="mt-3 text-xs text-rose-500" role="alert">{{ feedback }}</p>
          </div>
        </div>
      </section>

      <!-- 结果看板：按状态分流成三列，检测中多一列"进行中" -->
      <section v-else>
        <div class="mb-3 flex flex-wrap items-center gap-x-4 gap-y-2">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 text-sm text-muted-foreground transition-colors hover:text-foreground disabled:opacity-40"
            :disabled="running"
            @click="backToCompose"
          >
            <ArrowLeft class="h-4 w-4" aria-hidden="true" />
            {{ t('accountCheck.backToEdit') }}
          </button>
          <span class="text-sm font-semibold">{{ platformLabel }}</span>
          <span class="text-xs tabular-nums text-muted-foreground">{{ runStateLabel }} · {{ done }} / {{ rows.length }}</span>

          <div class="ml-auto flex flex-wrap items-center gap-2">
            <button v-if="running" type="button" class="rounded-lg border border-border px-3 py-1.5 text-xs hover:bg-secondary" @click="cancel">
              {{ t('accountCheck.cancel') }}
            </button>
            <button
              v-else-if="hasUnknown"
              type="button"
              class="rounded-lg border border-border px-3 py-1.5 text-xs hover:bg-secondary"
              @click="run(true)"
            >
              {{ t('accountCheck.retry') }}
            </button>
            <button
              type="button"
              class="rounded-lg border border-border px-3 py-1.5 text-xs hover:bg-secondary disabled:opacity-40"
              :disabled="!rows.length"
              @click="exportTxt"
            >
              {{ t('accountCheck.export') }}
            </button>
            <button
              type="button"
              class="rounded-lg border border-border px-3 py-1.5 text-xs hover:bg-secondary disabled:opacity-40"
              :disabled="!rows.length"
              @click="copyList"
            >
              {{ copiedAll ? t('accountCheck.copied', { n: rows.length }) : t('accountCheck.copy') }}
            </button>
          </div>
        </div>

        <div class="mb-5 h-1.5 overflow-hidden rounded-full bg-secondary">
          <div class="h-full rounded-full bg-primary transition-all duration-300" :style="{ width: progressPct + '%' }"></div>
        </div>

        <div class="grid gap-4 sm:grid-cols-2" :class="running ? 'xl:grid-cols-4' : 'xl:grid-cols-3'">
          <div
            v-for="lane in lanes"
            :key="lane.key"
            class="flex min-h-[220px] flex-col rounded-2xl border border-border bg-secondary/30 p-3"
          >
            <div class="mb-2 flex items-center justify-between px-1">
              <div class="flex items-center gap-2 text-sm font-medium">
                <span class="h-2 w-2 rounded-full" :class="lane.dot"></span>
                {{ lane.label }}
              </div>
              <span class="text-xs tabular-nums text-muted-foreground">{{ lane.items.length }}</span>
            </div>

            <div class="flex-1 space-y-2">
              <article
                v-for="row in lane.items"
                :key="row.index"
                class="group rounded-xl border border-border bg-card p-3"
                :class="lane.rail"
              >
                <div class="flex items-start gap-2">
                  <div class="min-w-0 flex-1">
                    <div class="flex items-baseline gap-2">
                      <span class="truncate font-mono text-[13px]">
                        {{ displayIdentifier(row.identifier) || t('accountCheck.line', { n: row.index }) }}
                      </span>
                      <span v-if="row.type" class="shrink-0 text-[10px] uppercase tracking-wide text-muted-foreground">
                        {{ row.type }}
                      </span>
                    </div>
                    <p class="mt-1 text-[12px] leading-relaxed text-muted-foreground">
                      {{ row.result.detail || t('accountCheck.pendingHint') }}
                      <span v-if="row.result.source"> · {{ row.result.source }}</span>
                    </p>
                    <div v-if="row.result.profile" class="mt-2 space-y-1 border-t border-border/60 pt-2 text-[11px] leading-relaxed text-muted-foreground">
                      <div v-if="row.result.profile.name || row.result.profile.handle" class="flex flex-wrap items-center gap-x-2 gap-y-1">
                        <span v-if="row.result.profile.name" class="font-medium text-foreground">{{ row.result.profile.name }}</span>
                        <span v-if="row.result.profile.handle" class="font-mono">@{{ row.result.profile.handle }}</span>
                        <span v-if="row.result.profile.verified" class="rounded bg-primary/10 px-1.5 py-0.5 text-[10px] text-primary">
                          {{ t('accountCheck.profile.verified') }}
                        </span>
                        <span v-if="row.result.profile.protected" class="rounded bg-amber-500/10 px-1.5 py-0.5 text-[10px] text-amber-500">
                          {{ t('accountCheck.profile.protected') }}
                        </span>
                      </div>
                      <p v-if="row.result.profile.bio" class="whitespace-pre-line break-words">{{ row.result.profile.bio }}</p>
                      <div
                        v-if="row.result.profile.followers != null || row.result.profile.following != null || row.result.profile.tweets != null"
                        class="flex flex-wrap gap-x-3 gap-y-0.5 tabular-nums"
                      >
                        <span v-if="row.result.profile.followers != null">{{ t('accountCheck.profile.followers') }} {{ formatCount(row.result.profile.followers) }}</span>
                        <span v-if="row.result.profile.following != null">{{ t('accountCheck.profile.following') }} {{ formatCount(row.result.profile.following) }}</span>
                        <span v-if="row.result.profile.tweets != null">{{ t('accountCheck.profile.tweets') }} {{ formatCount(row.result.profile.tweets) }}</span>
                      </div>
                      <div v-if="row.result.profile.location || row.result.profile.joined_at" class="flex flex-wrap gap-x-3 gap-y-0.5">
                        <span v-if="row.result.profile.location">{{ t('accountCheck.profile.location') }} {{ row.result.profile.location }}</span>
                        <span v-if="row.result.profile.joined_at">{{ t('accountCheck.profile.joined') }} {{ row.result.profile.joined_at }}</span>
                      </div>
                      <a
                        v-if="safeUrl(row.result.profile.website)"
                        :href="safeUrl(row.result.profile.website)"
                        target="_blank"
                        rel="noopener noreferrer"
                        class="block truncate text-primary hover:underline"
                      >
                        {{ row.result.profile.website }}
                      </a>
                    </div>
                  </div>
                  <button
                    v-if="row.identifier"
                    type="button"
                    class="shrink-0 rounded-md p-1 text-muted-foreground opacity-0 transition hover:bg-secondary hover:text-foreground group-hover:opacity-100 focus-visible:opacity-100"
                    :title="t('accountCheck.copyIdentifier')"
                    @click="copyOne(row.identifier)"
                  >
                    <Check v-if="copiedId === row.identifier" class="h-3.5 w-3.5 text-emerald-500" aria-hidden="true" />
                    <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
                  </button>
                </div>
              </article>

              <p v-if="!lane.items.length" class="px-1 py-10 text-center text-xs text-muted-foreground">
                {{ t('accountCheck.laneEmpty') }}
              </p>
            </div>
          </div>
        </div>
      </section>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowLeft, Check, Copy, Search, SearchCheck, ShieldCheck } from 'lucide-vue-next'
import AccountPlatformIcon from '../components/AccountPlatformIcon.vue'
import {
  accountCheckHealth,
  checkAccount,
  clearAccessGrant,
  loadAccessToken,
  saveAccessGrant,
  verifyGuestOrder,
  verifyUserOrders,
  type AccessGrant,
  type AccountCheckProfile,
  type AccountStatus,
} from '../api/accountCheck'
import { useUserAuthStore } from '../stores/userAuth'
import {
  displayIdentifier,
  identifierFrom,
  linesFrom,
  type AccountPlatform,
} from '../utils/accountIdentifiers'

type RowStatus = AccountStatus | 'pending'
type RunState = 'idle' | 'running' | 'done' | 'cancelled'

interface Row {
  index: number
  identifier: string | null
  type: string
  result: { status: RowStatus; detail: string; source: string; profile?: AccountCheckProfile | null }
}

interface Lane {
  key: string
  label: string
  dot: string
  rail: string
  items: Row[]
}

const { t } = useI18n()

const maxRows = 100
const platformList: Array<{ key: AccountPlatform; label: string }> = [
  { key: 'facebook', label: 'Facebook' },
  { key: 'instagram', label: 'Instagram' },
  { key: 'x', label: 'X / Twitter' },
  { key: 'gmail', label: 'Gmail' },
  { key: 'threads', label: 'Threads' },
  { key: 'tiktok', label: 'TikTok' },
  { key: 'github', label: 'GitHub' },
  { key: 'reddit', label: 'Reddit' },
]

const samples: Record<AccountPlatform, string> = {
  facebook: 'https://www.facebook.com/profile.php?id=20531316728',
  instagram: 'https://www.instagram.com/instagram/',
  x: '@XDevelopers',
  gmail: 'username@gmail.com',
  threads: 'https://www.threads.com/@threads',
  tiktok: 'https://www.tiktok.com/@tiktok',
  github: 'https://github.com/torvalds',
  reddit: 'https://www.reddit.com/user/spez',
}

const platform = ref<AccountPlatform>('x')
const phase = ref<'compose' | 'results'>('compose')
const drafts = reactive<Record<AccountPlatform, string>>({
  facebook: '',
  instagram: '',
  x: '',
  gmail: '',
  threads: '',
  tiktok: '',
  github: '',
  reddit: '',
})
const rows = ref<Row[]>([])
const running = ref(false)
const runState = ref<RunState>('idle')
const feedback = ref('')
const copiedAll = ref(false)
const copiedId = ref<string | null>(null)
const serviceReady = ref<boolean | null>(null)
const fileInput = ref<HTMLInputElement | null>(null)
let controller: AbortController | null = null

// 访问校验：购买门槛开启时，先验证订单再进入查活工具。
const auth = useUserAuthStore()
type AccessState = 'checking' | 'locked' | 'unlocked'
const access = ref<AccessState>('checking')
const accessToken = ref('')
const requirePurchase = ref(true)
const gateOrderNo = ref('')
const gateEmail = ref('')
const gateBusy = ref(false)
const gateError = ref('')

const inputText = computed({
  get: () => drafts[platform.value],
  set: (value: string) => {
    drafts[platform.value] = value
    rows.value = []
    runState.value = 'idle'
    feedback.value = ''
  },
})

const lineList = computed(() => linesFrom(inputText.value))
const lineCount = computed(() => lineList.value.length)
const overLimit = computed(() => lineCount.value > maxRows)
const platformLabel = computed(() => platformList.find((item) => item.key === platform.value)?.label ?? '')
const platformGuide = computed(() => t(`accountCheck.guide.${platform.value}`))
const canRun = computed(() => lineCount.value > 0 && !overLimit.value)
const recognizedCount = computed(
  () => lineList.value.filter((line) => identifierFrom(line, platform.value).match).length,
)
const recognizedLabel = computed(() =>
  overLimit.value
    ? t('accountCheck.overLimit', { max: maxRows })
    : recognizedCount.value
      ? t('accountCheck.recognized', { n: recognizedCount.value })
      : '',
)

const done = computed(() => rows.value.filter((row) => row.result.status !== 'pending').length)
const progressPct = computed(() =>
  rows.value.length ? Math.round((done.value / rows.value.length) * 100) : 0,
)
const hasUnknown = computed(() => rows.value.some((row) => row.result.status === 'unknown'))

const pendingRows = computed(() => rows.value.filter((row) => row.result.status === 'pending'))

const lanes = computed<Lane[]>(() => {
  const list: Lane[] = []
  if (running.value) {
    list.push({
      key: 'pending',
      label: t('accountCheck.lanePending'),
      dot: 'bg-muted-foreground/50 animate-pulse',
      rail: 'border-l-2 border-l-muted-foreground/20',
      items: pendingRows.value,
    })
  }
  list.push(
    {
      key: 'found',
      label: t('accountCheck.status.found'),
      dot: 'bg-emerald-500',
      rail: 'border-l-2 border-l-emerald-500/60',
      items: rows.value.filter((row) => row.result.status === 'found'),
    },
    {
      key: 'suspended',
      label: t('accountCheck.status.suspended'),
      dot: 'bg-rose-500',
      rail: 'border-l-2 border-l-rose-500/60',
      items: rows.value.filter((row) => row.result.status === 'suspended'),
    },
    {
      key: 'unknown',
      label: t('accountCheck.status.unknown'),
      dot: 'bg-amber-500',
      rail: 'border-l-2 border-l-amber-500/60',
      items: rows.value.filter((row) => row.result.status === 'unknown'),
    },
  )
  return list
})

const runStateLabel = computed(() => {
  if (runState.value === 'running') return t('accountCheck.running')
  if (runState.value === 'done') return t('accountCheck.done')
  if (runState.value === 'cancelled') return t('accountCheck.cancelled')
  return t('accountCheck.idle')
})

const serviceLabel = computed(() => {
  if (serviceReady.value === null) return t('accountCheck.serviceChecking')
  return serviceReady.value ? t('accountCheck.serviceReady') : t('accountCheck.serviceOffline')
})

const serviceDotClass = computed(() => {
  if (serviceReady.value === null) return 'bg-amber-500 animate-pulse'
  return serviceReady.value ? 'bg-emerald-500' : 'bg-rose-500'
})

function statusLabel(status: RowStatus): string {
  return t(`accountCheck.status.${status}`)
}

function selectPlatform(key: AccountPlatform) {
  if (running.value || platform.value === key) return
  platform.value = key
  rows.value = []
  runState.value = 'idle'
  feedback.value = ''
}

function fillSample() {
  drafts[platform.value] = samples[platform.value]
  rows.value = []
}

async function onImport(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (file.size > 256 * 1024) {
    feedback.value = t('accountCheck.fileTooLarge')
    return
  }
  try {
    let text = await file.text()
    text = text.replace(/^﻿/, '')
    if (text.trimStart().startsWith('[')) {
      const parsed = JSON.parse(text)
      if (Array.isArray(parsed)) {
        text = parsed.filter((item) => typeof item === 'string').join('\n')
      }
    }
    drafts[platform.value] = text
    rows.value = []
  } catch {
    feedback.value = t('accountCheck.fileInvalid')
  }
}

function clearInput() {
  drafts[platform.value] = ''
  rows.value = []
  runState.value = 'idle'
}

function cancel() {
  controller?.abort()
}

function backToCompose() {
  if (running.value) return
  phase.value = 'compose'
}

function applyGrant(grant: AccessGrant) {
  accessToken.value = grant.token
  saveAccessGrant(grant)
  access.value = 'unlocked'
}

function lockAccess(message = '') {
  clearAccessGrant()
  accessToken.value = ''
  access.value = 'locked'
  gateError.value = message
}

async function submitGate() {
  if (gateBusy.value) return
  const orderNo = gateOrderNo.value.trim()
  const email = gateEmail.value.trim()
  if (!orderNo || !email) {
    gateError.value = t('accountCheck.gate.required')
    return
  }

  gateBusy.value = true
  gateError.value = ''
  try {
    const grant = await verifyGuestOrder(orderNo, email)
    if (!grant?.token) throw new Error(t('accountCheck.gate.failed'))
    applyGrant(grant)
  } catch (error) {
    gateError.value = error instanceof Error ? error.message : t('accountCheck.gate.failed')
  } finally {
    gateBusy.value = false
  }
}

async function run(retry: boolean) {
  if (running.value) return

  if (requirePurchase.value) {
    const token = loadAccessToken()
    if (!token) {
      lockAccess(t('accountCheck.gate.expired'))
      return
    }
    accessToken.value = token
  }

  if (retry) {
    rows.value = rows.value.map((row) =>
      row.identifier && row.result.status === 'unknown'
        ? { ...row, result: { status: 'pending', detail: '', source: '' } }
        : row,
    )
  } else {
    const lines = lineList.value
    if (!lines.length || lines.length > maxRows) return
    rows.value = lines.map((line, index) => {
      const parsed = identifierFrom(line, platform.value)
      return {
        index: index + 1,
        identifier: parsed.match?.identifier ?? null,
        type: parsed.match?.type ?? '',
        result: parsed.match
          ? { status: 'pending', detail: '', source: '' }
          : {
              status: 'unknown' as RowStatus,
              detail: parsed.issue ?? t('accountCheck.noIdentifier'),
              source: t('accountCheck.localCheck'),
            },
      }
    })
  }

  phase.value = 'results'

  const groups = new Map<string, Row[]>()
  for (const row of rows.value) {
    if (row.result.status !== 'pending' || !row.identifier) continue
    const key = row.identifier.toLowerCase()
    const group = groups.get(key)
    if (group) group.push(row)
    else groups.set(key, [row])
  }
  const tasks = Array.from(groups.values())
  if (!tasks.length) {
    runState.value = 'done'
    return
  }

  const currentPlatform = platform.value
  controller = new AbortController()
  const signal = controller.signal
  running.value = true
  runState.value = 'running'

  let next = 0
  const concurrency = currentPlatform === 'gmail' ? 1 : 3
  const worker = async () => {
    while (!signal.aborted && next < tasks.length) {
      const group = tasks[next++]
      if (!group || !group.length) continue
      const identifier = group[0]?.identifier
      if (!identifier) continue
      try {
        const result = await checkAccount(currentPlatform, identifier, accessToken.value)
        for (const row of group) row.result = result
      } catch (error) {
        const message = error instanceof Error ? error.message : t('accountCheck.requestFailed')
        for (const row of group) {
          row.result = { status: 'unknown', detail: message, source: '' }
        }
      }
    }
  }

  await Promise.all(Array.from({ length: Math.min(concurrency, tasks.length) }, worker))

  if (signal.aborted) {
    for (const row of rows.value) {
      if (row.result.status === 'pending') {
        row.result = { status: 'unknown', detail: t('accountCheck.cancelledRow'), source: '' }
      }
    }
    runState.value = 'cancelled'
  } else {
    runState.value = 'done'
  }
  running.value = false
  controller = null
}

async function copyOne(identifier: string) {
  try {
    await navigator.clipboard.writeText(displayIdentifier(identifier))
    copiedId.value = identifier
    setTimeout(() => {
      if (copiedId.value === identifier) copiedId.value = null
    }, 1500)
  } catch {
    feedback.value = t('accountCheck.copyFailed')
  }
}

function formatCount(value?: number): string {
  return value == null ? '' : value.toLocaleString()
}

function safeUrl(raw?: string): string {
  if (!raw) return ''
  try {
    const url = new URL(raw)
    return url.protocol === 'http:' || url.protocol === 'https:' ? url.href : ''
  } catch {
    return ''
  }
}

function profileSummary(profile?: AccountCheckProfile | null): string {
  if (!profile) return ''
  const parts: string[] = []
  if (profile.name) parts.push(profile.name)
  if (profile.handle) parts.push(`@${profile.handle}`)
  if (profile.verified) parts.push(t('accountCheck.profile.verified'))
  if (profile.protected) parts.push(t('accountCheck.profile.protected'))
  if (profile.followers != null) parts.push(`${t('accountCheck.profile.followers')} ${formatCount(profile.followers)}`)
  if (profile.following != null) parts.push(`${t('accountCheck.profile.following')} ${formatCount(profile.following)}`)
  if (profile.tweets != null) parts.push(`${t('accountCheck.profile.tweets')} ${formatCount(profile.tweets)}`)
  if (profile.joined_at) parts.push(`${t('accountCheck.profile.joined')} ${profile.joined_at}`)
  if (profile.location) parts.push(`${t('accountCheck.profile.location')} ${profile.location}`)
  if (profile.website) parts.push(profile.website)
  if (profile.bio) parts.push(profile.bio)
  return parts.join(' | ')
}

function exportTxt() {
  const list = rows.value
  if (!list.length) return
  const header = [
    t('accountCheck.columnIdentifier'),
    t('accountCheck.columnStatus'),
    t('accountCheck.columnSource'),
    t('accountCheck.columnDetail'),
  ].join('\t')
  const body = list.map((row) =>
    [
      displayIdentifier(row.identifier) || `#${row.index}`,
      statusLabel(row.result.status),
      row.result.source,
      [row.result.detail, profileSummary(row.result.profile)].filter(Boolean).join(' | '),
    ].join('\t'),
  )
  const blob = new Blob(['﻿' + [header, ...body].join('\r\n')], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = `account-check-${platform.value}-${new Date().toISOString().slice(0, 10)}.txt`
  anchor.click()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

async function copyList() {
  const values = rows.value.map((row) => displayIdentifier(row.identifier)).filter(Boolean)
  if (!values.length) return
  try {
    await navigator.clipboard.writeText(values.join('\n'))
    copiedAll.value = true
    setTimeout(() => (copiedAll.value = false), 1500)
  } catch {
    feedback.value = t('accountCheck.copyFailed')
  }
}

onMounted(async () => {
  const health = await accountCheckHealth()
  serviceReady.value = health.ready
  requirePurchase.value = health.requirePurchase

  // 功能未启用或后台关闭了购买门槛时，直接进入工具页，保留原来的离线提示。
  if (!health.ready || !health.requirePurchase) {
    access.value = 'unlocked'
    return
  }

  const stored = loadAccessToken()
  if (stored) {
    accessToken.value = stored
    access.value = 'unlocked'
    return
  }

  // 已登录用户免填订单号，直接按名下已支付订单验证。
  if (auth.isAuthenticated) {
    try {
      const grant = await verifyUserOrders()
      if (grant?.token) {
        applyGrant(grant)
        return
      }
    } catch {
      // 名下没有已支付订单或接口异常时，回落到订单号验证表单。
    }
  }

  access.value = 'locked'
})
</script>
