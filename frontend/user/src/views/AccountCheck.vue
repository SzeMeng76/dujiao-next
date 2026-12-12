<template>
  <div class="min-h-screen bg-background pb-16 pt-24 text-foreground">
    <div class="container mx-auto max-w-6xl px-4">
      <header class="mb-8 flex flex-wrap items-end justify-between gap-4">
        <div class="flex items-center gap-3">
          <span class="flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl bg-primary/10 text-primary">
            <SearchCheck class="h-6 w-6" aria-hidden="true" />
          </span>
          <div>
            <h1 class="text-[28px] font-bold leading-tight tracking-tight">{{ t('accountCheck.title') }}</h1>
            <p class="mt-1 text-sm text-muted-foreground">{{ t('accountCheck.subtitle') }}</p>
          </div>
        </div>
        <span
          class="inline-flex items-center gap-2 rounded-full border border-border bg-card px-3 py-1.5 text-xs text-muted-foreground"
          role="status"
        >
          <span class="h-1.5 w-1.5 rounded-full" :class="serviceDotClass"></span>
          {{ serviceLabel }}
        </span>
      </header>

      <div class="mb-6 flex snap-x gap-2 overflow-x-auto pb-2">
        <button
          v-for="item in platformList"
          :key="item.key"
          type="button"
          :disabled="running"
          class="snap-start shrink-0 rounded-xl border px-4 py-2.5 text-sm font-medium transition-colors disabled:opacity-60"
          :class="platform === item.key
            ? 'border-primary/40 bg-primary/10 text-primary'
            : 'border-border bg-card text-muted-foreground hover:border-primary/30 hover:text-foreground'"
          @click="selectPlatform(item.key)"
        >
          {{ item.label }}
        </button>
      </div>

      <div class="grid gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.05fr)]">
        <section class="rounded-2xl border border-border bg-card p-5">
          <div class="flex items-center justify-between gap-3">
            <h2 class="text-base font-semibold">{{ t('accountCheck.inputTitle', { platform: platformLabel }) }}</h2>
            <span class="shrink-0 text-xs tabular-nums text-muted-foreground">
              {{ t('accountCheck.rowCount', { n: lineCount, max: maxRows }) }}
            </span>
          </div>
          <p class="mt-1 text-[13px] leading-relaxed text-muted-foreground">{{ platformGuide }}</p>

          <div class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-[13px]">
            <button type="button" class="text-primary hover:underline disabled:opacity-50" :disabled="running" @click="fillSample">
              {{ t('accountCheck.fillSample') }}
            </button>
            <button type="button" class="text-primary hover:underline disabled:opacity-50" :disabled="running" @click="fileInput?.click()">
              {{ t('accountCheck.importFile') }}
            </button>
            <button
              type="button"
              class="ml-auto text-muted-foreground hover:text-foreground disabled:opacity-50"
              :disabled="running || !inputText"
              @click="clearInput"
            >
              {{ t('accountCheck.clear') }}
            </button>
            <input ref="fileInput" type="file" accept=".txt,.json,text/plain,application/json" class="hidden" @change="onImport" />
          </div>

          <textarea
            v-model="inputText"
            :disabled="running"
            spellcheck="false"
            autocapitalize="off"
            autocomplete="off"
            :placeholder="t('accountCheck.placeholder')"
            class="mt-3 h-64 w-full resize-y rounded-xl border border-border bg-background/60 p-3 font-mono text-[13px] leading-relaxed outline-none transition-colors placeholder:text-muted-foreground/60 focus:border-primary/50"
          ></textarea>

          <div class="mt-2 flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
            <span>{{ recognizedLabel }}</span>
            <span>{{ t('accountCheck.privacy') }}</span>
          </div>

          <div class="mt-4 flex flex-wrap items-center gap-2">
            <button
              type="button"
              class="inline-flex items-center gap-2 rounded-xl bg-primary px-4 py-2.5 text-sm font-semibold text-primary-foreground transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
              :disabled="running || !canRun"
              @click="run(false)"
            >
              <Loader2 v-if="running" class="h-4 w-4 animate-spin" aria-hidden="true" />
              <Search v-else class="h-4 w-4" aria-hidden="true" />
              {{ running ? t('accountCheck.running') : t('accountCheck.run') }}
            </button>
            <button
              v-if="running"
              type="button"
              class="rounded-xl border border-border px-4 py-2.5 text-sm hover:bg-secondary"
              @click="cancel"
            >
              {{ t('accountCheck.cancel') }}
            </button>
            <button
              v-if="!running && hasUnknown"
              type="button"
              class="rounded-xl border border-border px-4 py-2.5 text-sm hover:bg-secondary"
              @click="run(true)"
            >
              {{ t('accountCheck.retry') }}
            </button>
          </div>

          <p v-if="feedback" class="mt-2 text-xs text-rose-500" role="alert">{{ feedback }}</p>
        </section>

        <section class="flex flex-col rounded-2xl border border-border bg-card p-5">
          <div class="flex items-center justify-between gap-3">
            <h2 class="text-base font-semibold">{{ t('accountCheck.resultTitle') }}</h2>
            <button
              type="button"
              class="text-xs text-muted-foreground hover:text-foreground disabled:opacity-50"
              :disabled="running || !visibleRows.length"
              @click="exportTxt"
            >
              {{ t('accountCheck.export') }}
            </button>
          </div>

          <div class="mt-3 flex items-center justify-between text-[13px] text-muted-foreground">
            <span>{{ runStateLabel }}</span>
            <span class="tabular-nums">{{ done }} / {{ rows.length }}</span>
          </div>
          <div class="mt-2 h-1.5 overflow-hidden rounded-full bg-secondary">
            <div class="h-full rounded-full bg-primary transition-all duration-300" :style="{ width: progressPct + '%' }"></div>
          </div>

          <div class="mt-3 flex flex-wrap gap-1.5" role="group" :aria-label="t('accountCheck.filterLabel')">
            <button
              v-for="item in filters"
              :key="item.key"
              type="button"
              class="rounded-full border px-3 py-1 text-xs transition-colors"
              :class="filter === item.key
                ? 'border-primary/40 bg-primary/10 text-primary'
                : 'border-border text-muted-foreground hover:text-foreground'"
              @click="filter = item.key"
            >
              {{ item.label }} <span class="tabular-nums">{{ item.count }}</span>
            </button>
          </div>

          <div class="mt-3 min-h-[260px] flex-1 space-y-1.5 overflow-y-auto pr-1">
            <div
              v-for="row in visibleRows"
              :key="row.index"
              class="flex items-start gap-3 rounded-xl bg-secondary/50 px-3 py-2.5"
            >
              <span class="mt-1.5 h-2 w-2 shrink-0 rounded-full" :class="statusDotClass(row.result.status)"></span>
              <div class="min-w-0 flex-1">
                <div class="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
                  <span class="truncate font-mono text-[13px]">{{ displayIdentifier(row.identifier) || t('accountCheck.line', { n: row.index }) }}</span>
                  <span v-if="row.type" class="text-[11px] text-muted-foreground">{{ row.type }}</span>
                </div>
                <p class="mt-0.5 text-[12px] leading-relaxed text-muted-foreground">
                  {{ row.result.detail || t('accountCheck.pendingHint') }}
                  <span v-if="row.result.source"> · {{ row.result.source }}</span>
                </p>
              </div>
              <span class="shrink-0 rounded-full px-2 py-0.5 text-[11px] font-medium" :class="statusPillClass(row.result.status)">
                {{ statusLabel(row.result.status) }}
              </span>
            </div>

            <div v-if="!visibleRows.length" class="flex h-full flex-col items-center justify-center py-16 text-center">
              <Inbox class="h-10 w-10 text-muted-foreground/50" :stroke-width="1.5" aria-hidden="true" />
              <p class="mt-3 text-sm font-medium">{{ rows.length ? t('accountCheck.filteredEmpty') : t('accountCheck.emptyTitle') }}</p>
              <p class="mt-1 text-xs text-muted-foreground">{{ rows.length ? t('accountCheck.filteredHint') : t('accountCheck.emptyHint') }}</p>
            </div>
          </div>

          <div class="mt-3 flex items-center justify-between gap-3 border-t border-border pt-3 text-xs text-muted-foreground">
            <span>{{ t('accountCheck.shown', { n: visibleRows.length }) }}</span>
            <button
              type="button"
              class="hover:text-foreground disabled:opacity-50"
              :disabled="!visibleRows.length"
              @click="copyList"
            >
              {{ copied ? t('accountCheck.copied', { n: visibleRows.length }) : t('accountCheck.copy') }}
            </button>
          </div>
        </section>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Inbox, Loader2, Search, SearchCheck } from 'lucide-vue-next'
import { accountCheckHealth, checkAccount, type AccountStatus } from '../api/accountCheck'
import {
  displayIdentifier,
  identifierFrom,
  linesFrom,
  type AccountPlatform,
} from '../utils/accountIdentifiers'

type RowStatus = AccountStatus | 'pending'
type FilterKey = 'all' | AccountStatus
type RunState = 'idle' | 'running' | 'done' | 'cancelled'

interface Row {
  index: number
  identifier: string | null
  type: string
  result: { status: RowStatus; detail: string; source: string }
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
]

const samples: Record<AccountPlatform, string> = {
  facebook: 'https://www.facebook.com/profile.php?id=20531316728',
  instagram: 'https://www.instagram.com/instagram/',
  x: '@XDevelopers',
  gmail: 'username@gmail.com',
  threads: 'https://www.threads.com/@threads',
  tiktok: 'https://www.tiktok.com/@tiktok',
}

const platform = ref<AccountPlatform>('x')
const drafts = reactive<Record<AccountPlatform, string>>({
  facebook: '',
  instagram: '',
  x: '',
  gmail: '',
  threads: '',
  tiktok: '',
})
const rows = ref<Row[]>([])
const running = ref(false)
const filter = ref<FilterKey>('all')
const runState = ref<RunState>('idle')
const feedback = ref('')
const copied = ref(false)
const serviceReady = ref<boolean | null>(null)
const fileInput = ref<HTMLInputElement | null>(null)
let controller: AbortController | null = null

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

const counts = computed<Record<FilterKey, number>>(() => {
  const result: Record<FilterKey, number> = { all: rows.value.length, found: 0, suspended: 0, unknown: 0 }
  for (const row of rows.value) {
    if (row.result.status !== 'pending') result[row.result.status] += 1
  }
  return result
})

const done = computed(() => rows.value.filter((row) => row.result.status !== 'pending').length)
const progressPct = computed(() =>
  rows.value.length ? Math.round((done.value / rows.value.length) * 100) : 0,
)
const hasUnknown = computed(() => rows.value.some((row) => row.result.status === 'unknown'))
const visibleRows = computed(() =>
  filter.value === 'all' ? rows.value : rows.value.filter((row) => row.result.status === filter.value),
)

const filters = computed(() => [
  { key: 'all' as FilterKey, label: t('accountCheck.filter.all'), count: counts.value.all },
  { key: 'found' as FilterKey, label: t('accountCheck.filter.found'), count: counts.value.found },
  { key: 'suspended' as FilterKey, label: t('accountCheck.filter.suspended'), count: counts.value.suspended },
  { key: 'unknown' as FilterKey, label: t('accountCheck.filter.unknown'), count: counts.value.unknown },
])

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

function statusDotClass(status: RowStatus): string {
  if (status === 'found') return 'bg-emerald-500'
  if (status === 'suspended') return 'bg-rose-500'
  if (status === 'unknown') return 'bg-amber-500'
  return 'bg-muted-foreground/40 animate-pulse'
}

function statusPillClass(status: RowStatus): string {
  if (status === 'found') return 'bg-emerald-500/10 text-emerald-500'
  if (status === 'suspended') return 'bg-rose-500/10 text-rose-500'
  if (status === 'unknown') return 'bg-amber-500/10 text-amber-500'
  return 'bg-secondary text-muted-foreground'
}

function selectPlatform(key: AccountPlatform) {
  if (running.value || platform.value === key) return
  platform.value = key
  rows.value = []
  filter.value = 'all'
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
  filter.value = 'all'
  runState.value = 'idle'
}

function cancel() {
  controller?.abort()
}

async function run(retry: boolean) {
  if (running.value) return

  if (retry) {
    rows.value = rows.value.map((row) =>
      row.identifier && row.result.status === 'unknown'
        ? { ...row, result: { status: 'pending', detail: '', source: '' } }
        : row,
    )
    filter.value = 'all'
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
    filter.value = 'all'
  }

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
        const result = await checkAccount(currentPlatform, identifier)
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

function exportTxt() {
  const list = visibleRows.value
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
      row.result.detail,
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
  const values = visibleRows.value.map((row) => displayIdentifier(row.identifier)).filter(Boolean)
  if (!values.length) return
  try {
    await navigator.clipboard.writeText(values.join('\n'))
    copied.value = true
    setTimeout(() => (copied.value = false), 1500)
  } catch {
    feedback.value = t('accountCheck.copyFailed')
  }
}

onMounted(async () => {
  serviceReady.value = await accountCheckHealth()
})
</script>
