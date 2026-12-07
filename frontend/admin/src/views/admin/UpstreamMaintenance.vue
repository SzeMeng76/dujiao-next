<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AdminCategory, AdminSiteConnection } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Dialog, DialogScrollContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import TableSkeleton from '@/components/TableSkeleton.vue'
import ListPagination from '@/components/ListPagination.vue'
import { useListRefresh, type ListFetchOptions } from '@/composables/useListRefresh'
import { confirmAction } from '@/utils/confirm'
import { notifyError, notifySuccess } from '@/utils/notify'
import { formatDate, getLocalizedText } from '@/utils/format'

interface MaintenanceRun {
  id: number
  connection_id: number
  trigger: string
  mode: string
  status: string
  planned_count: number
  checked_count: number
  changed_count: number
  failed_count: number
  error_message?: string
  started_at: string
  finished_at?: string
}

interface MaintenanceChange {
  id: number
  run_id: number
  connection_id: number
  kind: string
  upstream_product_id: number
  local_product_id: number
  upstream_sku_id: number
  local_sku_id: number
  field: string
  old_value: string
  new_value: string
  message: string
  created_at: string
}

interface UpstreamNewProduct {
  id: number
  connection_id: number
  upstream_product_id: number
  title: string
  category_id: number
  price_amount: string
  currency: string
  status: string
  first_seen_at: string
}

const { t } = useI18n()
const activeTab = ref<'logs' | 'new' | 'balance' | 'review'>('logs')
const loading = ref(true)
const { refreshing, refreshList } = useListRefresh()
const runs = ref<MaintenanceRun[]>([])
const connections = ref<AdminSiteConnection[]>([])
const pagination = reactive({ page: 1, page_size: 20, total: 0, total_page: 1 })
const filters = reactive({ connection_id: '__all__', status: '__all__' })

const detailOpen = ref(false)
const detailRun = ref<MaintenanceRun | null>(null)
const changes = ref<MaintenanceChange[]>([])
const loadingChanges = ref(false)
const changePagination = reactive({ page: 1, page_size: 100, total: 0, total_page: 1 })

// 新品待处理
const newProducts = ref<UpstreamNewProduct[]>([])
const loadingNewProducts = ref(false)
const newPagination = reactive({ page: 1, page_size: 20, total: 0, total_page: 1 })
const categories = ref<AdminCategory[]>([])
const importDialogOpen = ref(false)
const importTarget = ref<UpstreamNewProduct | null>(null)
const importCategoryId = ref('__none__')
const importAutoCreate = ref(false)
const importing = ref(false)

// 余额总览
const lowBalanceThreshold = ref<number | null>(null)
const pingingAll = ref(false)
const pingProgress = reactive({ done: 0, total: 0 })

// 下架复查（跨批次的下架/恢复记录）
const reviewChanges = ref<MaintenanceChange[]>([])
const loadingReview = ref(false)
const reviewPagination = reactive({ page: 1, page_size: 20, total: 0, total_page: 1 })

const pageSizeOptions = [10, 20, 50, 100]

const categoryOptions = computed(() => {
  const byParent = new Map<number, AdminCategory[]>()
  for (const category of categories.value) {
    const key = category.parent_id || 0
    if (!byParent.has(key)) byParent.set(key, [])
    byParent.get(key)!.push(category)
  }
  const result: { id: number; label: string; depth: number }[] = []
  const walk = (parentID: number, depth: number) => {
    for (const category of byParent.get(parentID) || []) {
      result.push({ id: category.id, label: getLocalizedText(category.name), depth })
      walk(category.id, depth + 1)
    }
  }
  walk(0, 0)
  return result
})

const fetchConnections = async () => {
  try {
    const res = await adminAPI.getSiteConnections({ page: 1, page_size: 200 })
    connections.value = res.data.data || []
  } catch {
    connections.value = []
  }
}

// 逐个 Ping 连接以刷新余额。串行执行，避免同时打满上游限流。
const pingAllConnections = async () => {
  if (pingingAll.value || connections.value.length === 0) return
  pingingAll.value = true
  pingProgress.done = 0
  pingProgress.total = connections.value.length
  const failures: string[] = []
  try {
    for (const conn of connections.value) {
      try {
        await adminAPI.pingSiteConnection(conn.id)
      } catch (err: any) {
        failures.push(`${conn.name}: ${err?.response?.data?.message || err?.message || ''}`)
      }
      pingProgress.done += 1
    }
    await fetchConnections()
    if (failures.length > 0) {
      notifyError(failures.join('\n'))
    } else {
      notifySuccess(t('upstreamMaintenance.balance.pingAllSuccess', { count: connections.value.length }))
    }
  } finally {
    pingingAll.value = false
  }
}

const fetchThreshold = async () => {
  try {
    const res = await adminAPI.getSettings({ key: 'upstream_sync_config' })
    const data = res.data?.data as Record<string, unknown> | undefined
    const parsed = typeof data?.low_balance_threshold === 'string' ? Number(data.low_balance_threshold) : NaN
    lowBalanceThreshold.value = Number.isFinite(parsed) && parsed > 0 ? parsed : null
  } catch {
    lowBalanceThreshold.value = null
  }
}

const connBalance = (connection: AdminSiteConnection) => String((connection as unknown as Record<string, unknown>).last_balance ?? '')
const connBalanceCurrency = (connection: AdminSiteConnection) => String((connection as unknown as Record<string, unknown>).last_balance_currency ?? '')
const connBalanceAt = (connection: AdminSiteConnection) => {
  const value = (connection as unknown as Record<string, unknown>).last_balance_at
  return typeof value === 'string' ? value : ''
}

const balanceStatus = (connection: AdminSiteConnection) => {
  const raw = String((connection as unknown as Record<string, unknown>).last_balance ?? '').trim()
  if (!raw) return 'unknown'
  const amount = Number(raw)
  if (!Number.isFinite(amount)) return 'unknown'
  if (lowBalanceThreshold.value !== null && amount < lowBalanceThreshold.value) return 'low'
  return 'ok'
}

const fetchCategories = async () => {
  try {
    const res = await adminAPI.getCategories()
    categories.value = res.data.data || []
  } catch {
    categories.value = []
  }
}

const fetchRuns = async (page = 1, options: ListFetchOptions = {}) => {
  if (!options.preserveRows) loading.value = true
  try {
    const params: Record<string, unknown> = { page, page_size: pagination.page_size }
    if (filters.connection_id && filters.connection_id !== '__all__') params.connection_id = filters.connection_id
    if (filters.status && filters.status !== '__all__') params.status = filters.status

    const res = await adminAPI.getUpstreamMaintenanceRuns(params)
    const data = res.data.data || {}
    runs.value = data.items || []
    pagination.page = data.page || page
    pagination.page_size = data.page_size || pagination.page_size
    pagination.total = data.total || 0
    pagination.total_page = Math.max(1, Math.ceil(pagination.total / pagination.page_size))
  } catch (err: any) {
    notifyError(err?.response?.data?.message || err?.message)
    runs.value = []
    pagination.total = 0
    pagination.total_page = 1
  } finally {
    loading.value = false
  }
}

const fetchNewProducts = async (page = 1) => {
  loadingNewProducts.value = true
  try {
    const params: Record<string, unknown> = { page, page_size: newPagination.page_size }
    if (filters.connection_id && filters.connection_id !== '__all__') params.connection_id = filters.connection_id

    const res = await adminAPI.getUpstreamNewProducts(params)
    const data = res.data.data || {}
    newProducts.value = data.items || []
    newPagination.page = data.page || page
    newPagination.page_size = data.page_size || newPagination.page_size
    newPagination.total = data.total || 0
    newPagination.total_page = Math.max(1, Math.ceil(newPagination.total / newPagination.page_size))
  } catch (err: any) {
    notifyError(err?.response?.data?.message || err?.message)
    newProducts.value = []
    newPagination.total = 0
    newPagination.total_page = 1
  } finally {
    loadingNewProducts.value = false
  }
}

const fetchChanges = async (run: MaintenanceRun, page = 1) => {
  loadingChanges.value = true
  try {
    const res = await adminAPI.getUpstreamMaintenanceChanges(run.id, { page, page_size: changePagination.page_size })
    const data = res.data.data || {}
    changes.value = data.items || []
    changePagination.page = data.page || page
    changePagination.page_size = data.page_size || changePagination.page_size
    changePagination.total = data.total || 0
    changePagination.total_page = Math.max(1, Math.ceil(changePagination.total / changePagination.page_size))
  } catch (err: any) {
    notifyError(err?.response?.data?.message || err?.message)
    changes.value = []
    changePagination.total = 0
    changePagination.total_page = 1
  } finally {
    loadingChanges.value = false
  }
}

const openDetail = async (run: MaintenanceRun) => {
  detailRun.value = run
  detailOpen.value = true
  changePagination.page = 1
  await fetchChanges(run, 1)
}

const fetchReviewChanges = async (page = 1) => {
  loadingReview.value = true
  try {
    const params: Record<string, unknown> = {
      page,
      page_size: reviewPagination.page_size,
      kinds: 'delist,restore',
    }
    if (filters.connection_id && filters.connection_id !== '__all__') params.connection_id = filters.connection_id

    const res = await adminAPI.getUpstreamMaintenanceChangeFeed(params)
    const data = res.data.data || {}
    reviewChanges.value = data.items || []
    reviewPagination.page = data.page || page
    reviewPagination.page_size = data.page_size || reviewPagination.page_size
    reviewPagination.total = data.total || 0
    reviewPagination.total_page = Math.max(1, Math.ceil(reviewPagination.total / reviewPagination.page_size))
  } catch (err: any) {
    notifyError(err?.response?.data?.message || err?.message)
    reviewChanges.value = []
    reviewPagination.total = 0
    reviewPagination.total_page = 1
  } finally {
    loadingReview.value = false
  }
}

const handleFilterChange = () => {
  if (activeTab.value === 'new') {
    fetchNewProducts(1)
    return
  }
  if (activeTab.value === 'review') {
    fetchReviewChanges(1)
    return
  }
  fetchRuns(1)
}
const changePage = (page: number) => fetchRuns(page)
const changePageSize = (size: number) => {
  if (size === pagination.page_size) return
  pagination.page_size = size
  fetchRuns(1)
}
const changeNewPage = (page: number) => fetchNewProducts(page)
const changeNewPageSize = (size: number) => {
  if (size === newPagination.page_size) return
  newPagination.page_size = size
  fetchNewProducts(1)
}
const changeDetailPage = (page: number) => {
  if (detailRun.value) fetchChanges(detailRun.value, page)
}
const changeReviewPage = (page: number) => fetchReviewChanges(page)

const refresh = () => {
  if (activeTab.value === 'new') {
    refreshList(() => fetchNewProducts(1))
    return
  }
  if (activeTab.value === 'review') {
    refreshList(() => fetchReviewChanges(1))
    return
  }
  refreshList(() => fetchRuns(1, { preserveRows: true }))
}

const openImport = (product: UpstreamNewProduct) => {
  importTarget.value = product
  importCategoryId.value = '__none__'
  importAutoCreate.value = false
  importDialogOpen.value = true
}

const handleImportNew = async () => {
  const target = importTarget.value
  if (!target) return
  if (!importAutoCreate.value && importCategoryId.value === '__none__') {
    notifyError(t('upstreamMaintenance.newProducts.selectCategoryFirst'))
    return
  }
  importing.value = true
  try {
    await adminAPI.batchImportUpstreamProducts({
      connection_id: target.connection_id,
      upstream_product_ids: [target.upstream_product_id],
      category_id: importCategoryId.value !== '__none__' ? Number(importCategoryId.value) : undefined,
      auto_create_category: importAutoCreate.value,
    })
    notifySuccess(t('upstreamMaintenance.newProducts.importSuccess'))
    importDialogOpen.value = false
    await Promise.all([fetchNewProducts(newPagination.page), fetchRuns(1, { preserveRows: true })])
  } catch (err: any) {
    notifyError(err?.response?.data?.message || err?.message)
  } finally {
    importing.value = false
  }
}

const handleIgnore = async (product: UpstreamNewProduct) => {
  const confirmed = await confirmAction({
    description: t('upstreamMaintenance.newProducts.ignoreConfirm', { title: product.title || `#${product.upstream_product_id}` }),
    confirmText: t('upstreamMaintenance.newProducts.ignore'),
    variant: 'destructive',
  })
  if (!confirmed) return
  try {
    await adminAPI.ignoreUpstreamNewProducts({
      connection_id: product.connection_id,
      upstream_product_ids: [product.upstream_product_id],
    })
    notifySuccess(t('upstreamMaintenance.newProducts.ignoreSuccess'))
    await fetchNewProducts(newPagination.page)
  } catch (err: any) {
    notifyError(err?.response?.data?.message || err?.message)
  }
}

const connectionName = (id: number) => connections.value.find((c) => c.id === id)?.name || `#${id}`

const statusClass = (status: string) => {
  if (status === 'success') return 'text-emerald-700 bg-emerald-50 border-emerald-200'
  if (status === 'failed') return 'text-red-700 bg-red-50 border-red-200'
  return 'text-amber-700 bg-amber-50 border-amber-200'
}

const kindLabel = (kind: string) => t(`upstreamMaintenance.kinds.${kind}`, kind)

watch(activeTab, (tab) => {
  if (tab === 'new' && newProducts.value.length === 0) fetchNewProducts(1)
  if (tab === 'review' && reviewChanges.value.length === 0) fetchReviewChanges(1)
})

onMounted(() => {
  fetchConnections()
  fetchCategories()
  fetchThreshold()
  fetchRuns(1)
})
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <h1 class="text-2xl font-semibold">{{ t('upstreamMaintenance.title') }}</h1>
      <Button variant="outline" :disabled="refreshing" @click="refresh">{{ t('upstreamMaintenance.refresh') }}</Button>
    </div>

    <div class="flex items-center gap-1 rounded-lg border border-border p-0.5 w-fit">
      <button
        class="rounded-md px-3 py-1.5 text-xs font-medium transition-colors"
        :class="activeTab === 'logs' ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:text-foreground'"
        @click="activeTab = 'logs'"
      >{{ t('upstreamMaintenance.tabs.logs') }}</button>
      <button
        class="rounded-md px-3 py-1.5 text-xs font-medium transition-colors"
        :class="activeTab === 'new' ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:text-foreground'"
        @click="activeTab = 'new'"
      >{{ t('upstreamMaintenance.tabs.newProducts') }}</button>
      <button
        class="rounded-md px-3 py-1.5 text-xs font-medium transition-colors"
        :class="activeTab === 'balance' ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:text-foreground'"
        @click="activeTab = 'balance'"
      >{{ t('upstreamMaintenance.tabs.balance') }}</button>
      <button
        class="rounded-md px-3 py-1.5 text-xs font-medium transition-colors"
        :class="activeTab === 'review' ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:text-foreground'"
        @click="activeTab = 'review'"
      >{{ t('upstreamMaintenance.tabs.review') }}</button>
    </div>

    <div class="rounded-xl border border-border bg-card p-4 shadow-sm">
      <div class="flex flex-wrap items-center gap-3">
        <Select v-model="filters.connection_id" @update:modelValue="handleFilterChange">
          <SelectTrigger class="h-9 w-full sm:w-[220px]">
            <SelectValue :placeholder="t('upstreamMaintenance.filters.connectionPlaceholder')" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="__all__">{{ t('upstreamMaintenance.filters.allConnections') }}</SelectItem>
            <SelectItem v-for="conn in connections" :key="conn.id" :value="String(conn.id)">{{ conn.name }}</SelectItem>
          </SelectContent>
        </Select>
        <Select v-if="activeTab === 'logs'" v-model="filters.status" @update:modelValue="handleFilterChange">
          <SelectTrigger class="h-9 w-full sm:w-[180px]">
            <SelectValue :placeholder="t('upstreamMaintenance.filters.statusPlaceholder')" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="__all__">{{ t('upstreamMaintenance.filters.allStatus') }}</SelectItem>
            <SelectItem value="running">{{ t('upstreamMaintenance.status.running') }}</SelectItem>
            <SelectItem value="success">{{ t('upstreamMaintenance.status.success') }}</SelectItem>
            <SelectItem value="failed">{{ t('upstreamMaintenance.status.failed') }}</SelectItem>
          </SelectContent>
        </Select>
      </div>
    </div>

    <!-- ===== 维护日志 ===== -->
    <div v-if="activeTab === 'logs'" class="rounded-xl border border-border bg-card shadow-sm">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{{ t('upstreamMaintenance.columns.time') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.columns.connection') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.columns.mode') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.columns.summary') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.columns.status') }}</TableHead>
            <TableHead class="text-right">{{ t('upstreamMaintenance.columns.actions') }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-if="loading">
            <TableCell :colspan="6" class="p-0">
              <TableSkeleton :columns="6" :rows="5" />
            </TableCell>
          </TableRow>
          <TableRow v-else-if="runs.length === 0">
            <TableCell :colspan="6" class="py-10 text-center text-sm text-muted-foreground">{{ t('upstreamMaintenance.empty') }}</TableCell>
          </TableRow>
          <TableRow v-for="run in runs" v-else :key="run.id">
            <TableCell class="text-sm text-muted-foreground">{{ formatDate(run.started_at) }}</TableCell>
            <TableCell class="text-sm">{{ connectionName(run.connection_id) }}</TableCell>
            <TableCell class="text-sm">
              <span class="text-muted-foreground">{{ t(`upstreamMaintenance.triggers.${run.trigger}`, run.trigger) }}</span>
              <span class="mx-1 text-muted-foreground">/</span>
              <span>{{ t(`upstreamMaintenance.modes.${run.mode}`, run.mode) }}</span>
            </TableCell>
            <TableCell class="text-sm">
              {{ t('upstreamMaintenance.summaryText', {
                planned: run.planned_count,
                checked: run.checked_count,
                changed: run.changed_count,
                failed: run.failed_count,
              }) }}
            </TableCell>
            <TableCell>
              <span class="inline-flex rounded-full border px-2 py-0.5 text-[11px]" :class="statusClass(run.status)">
                {{ t(`upstreamMaintenance.status.${run.status}`, run.status) }}
              </span>
            </TableCell>
            <TableCell class="text-right">
              <Button size="sm" variant="outline" class="h-7 text-xs" @click="openDetail(run)">{{ t('upstreamMaintenance.viewChanges') }}</Button>
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
      <ListPagination
        :page="pagination.page"
        :total-page="pagination.total_page"
        :total="pagination.total"
        :page-size="pagination.page_size"
        :page-size-options="pageSizeOptions"
        @change-page="changePage"
        @change-page-size="changePageSize"
      />
    </div>

    <!-- ===== 新品待处理 ===== -->
    <div v-else-if="activeTab === 'new'" class="rounded-xl border border-border bg-card shadow-sm">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{{ t('upstreamMaintenance.newProducts.columns.product') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.newProducts.columns.upstreamId') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.newProducts.columns.category') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.newProducts.columns.price') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.newProducts.columns.firstSeen') }}</TableHead>
            <TableHead class="text-right">{{ t('upstreamMaintenance.columns.actions') }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-if="loadingNewProducts">
            <TableCell :colspan="6" class="p-0">
              <TableSkeleton :columns="6" :rows="5" />
            </TableCell>
          </TableRow>
          <TableRow v-else-if="newProducts.length === 0">
            <TableCell :colspan="6" class="py-10 text-center text-sm text-muted-foreground">{{ t('upstreamMaintenance.newProducts.empty') }}</TableCell>
          </TableRow>
          <TableRow v-for="product in newProducts" v-else :key="product.id">
            <TableCell class="text-sm">
              <span class="break-words">{{ product.title || '-' }}</span>
            </TableCell>
            <TableCell class="font-mono text-xs text-muted-foreground">#{{ product.upstream_product_id }}</TableCell>
            <TableCell class="text-xs text-muted-foreground">
              <span v-if="product.category_id" class="font-mono">#{{ product.category_id }}</span>
              <span v-else>{{ t('upstreamMaintenance.newProducts.uncategorized') }}</span>
            </TableCell>
            <TableCell class="text-sm font-mono">{{ product.price_amount }}<span v-if="product.currency" class="ml-1 text-xs text-muted-foreground">{{ product.currency }}</span></TableCell>
            <TableCell class="text-sm text-muted-foreground">{{ formatDate(product.first_seen_at) }}</TableCell>
            <TableCell class="text-right">
              <div class="flex items-center justify-end gap-2">
                <Button size="sm" class="h-7 text-xs" @click="openImport(product)">{{ t('upstreamMaintenance.newProducts.import') }}</Button>
                <Button size="sm" variant="outline" class="h-7 text-xs" @click="handleIgnore(product)">{{ t('upstreamMaintenance.newProducts.ignore') }}</Button>
              </div>
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
      <ListPagination
        :page="newPagination.page"
        :total-page="newPagination.total_page"
        :total="newPagination.total"
        :page-size="newPagination.page_size"
        :page-size-options="pageSizeOptions"
        @change-page="changeNewPage"
        @change-page-size="changeNewPageSize"
      />
    </div>

    <!-- ===== 余额总览 ===== -->
    <div v-else-if="activeTab === 'balance'" class="rounded-xl border border-border bg-card shadow-sm">
      <div class="flex flex-col gap-2 border-b border-border/50 px-4 py-3 text-xs text-muted-foreground sm:flex-row sm:items-center sm:justify-between">
        <div>
          <span v-if="lowBalanceThreshold !== null">{{ t('upstreamMaintenance.balance.thresholdHint', { threshold: lowBalanceThreshold }) }}</span>
          <span v-else>{{ t('upstreamMaintenance.balance.noThreshold') }}</span>
          <span class="ml-1">{{ t('upstreamMaintenance.balance.pingHint') }}</span>
        </div>
        <Button
          size="sm"
          variant="outline"
          class="h-7 shrink-0 text-xs"
          :disabled="pingingAll || connections.length === 0"
          @click="pingAllConnections"
        >
          {{ pingingAll
            ? t('upstreamMaintenance.balance.pinging', { done: pingProgress.done, total: pingProgress.total })
            : t('upstreamMaintenance.balance.pingAll') }}
        </Button>
      </div>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{{ t('upstreamMaintenance.balance.columns.connection') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.balance.columns.balance') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.balance.columns.lastUpdated') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.balance.columns.status') }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-if="connections.length === 0">
            <TableCell :colspan="4" class="py-10 text-center text-sm text-muted-foreground">{{ t('upstreamMaintenance.balance.empty') }}</TableCell>
          </TableRow>
          <TableRow v-for="conn in connections" v-else :key="conn.id">
            <TableCell class="text-sm">{{ conn.name }}</TableCell>
            <TableCell class="text-sm font-mono">
              <template v-if="connBalance(conn)">
                {{ connBalance(conn) }}<span v-if="connBalanceCurrency(conn)" class="ml-1 text-xs text-muted-foreground">{{ connBalanceCurrency(conn) }}</span>
              </template>
              <span v-else class="text-muted-foreground">{{ t('upstreamMaintenance.balance.notDetected') }}</span>
            </TableCell>
            <TableCell class="text-sm text-muted-foreground">{{ connBalanceAt(conn) ? formatDate(connBalanceAt(conn)) : '-' }}</TableCell>
            <TableCell>
              <span
                class="inline-flex rounded-full border px-2 py-0.5 text-[11px]"
                :class="balanceStatus(conn) === 'low'
                  ? 'text-red-700 bg-red-50 border-red-200'
                  : balanceStatus(conn) === 'ok'
                    ? 'text-emerald-700 bg-emerald-50 border-emerald-200'
                    : 'text-muted-foreground bg-muted/30 border-border'"
              >
                {{ t(`upstreamMaintenance.balance.status.${balanceStatus(conn)}`) }}
              </span>
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </div>

    <!-- ===== 下架复查 ===== -->
    <div v-else class="rounded-xl border border-border bg-card shadow-sm">
      <div class="border-b border-border/50 px-4 py-3 text-xs text-muted-foreground">{{ t('upstreamMaintenance.review.hint') }}</div>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{{ t('upstreamMaintenance.review.columns.time') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.review.columns.connection') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.review.columns.product') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.review.columns.kind') }}</TableHead>
            <TableHead>{{ t('upstreamMaintenance.review.columns.change') }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-if="loadingReview">
            <TableCell :colspan="5" class="p-0">
              <TableSkeleton :columns="5" :rows="5" />
            </TableCell>
          </TableRow>
          <TableRow v-else-if="reviewChanges.length === 0">
            <TableCell :colspan="5" class="py-10 text-center text-sm text-muted-foreground">{{ t('upstreamMaintenance.review.empty') }}</TableCell>
          </TableRow>
          <TableRow v-for="change in reviewChanges" v-else :key="change.id">
            <TableCell class="text-sm text-muted-foreground">{{ formatDate(change.created_at) }}</TableCell>
            <TableCell class="text-sm">{{ connectionName(change.connection_id) }}</TableCell>
            <TableCell class="text-xs">
              <span class="font-mono">#{{ change.upstream_product_id }}</span>
              <span v-if="change.local_product_id" class="ml-1 text-muted-foreground">→ #{{ change.local_product_id }}</span>
            </TableCell>
            <TableCell class="text-sm">{{ kindLabel(change.kind) }}</TableCell>
            <TableCell class="text-xs">
              <span class="font-mono">{{ change.old_value || '-' }}</span>
              <span class="mx-1 text-muted-foreground">→</span>
              <span class="font-mono">{{ change.new_value || '-' }}</span>
              <span v-if="change.message" class="ml-2 text-muted-foreground">{{ change.message }}</span>
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
      <ListPagination
        :page="reviewPagination.page"
        :total-page="reviewPagination.total_page"
        :total="reviewPagination.total"
        :page-size="reviewPagination.page_size"
        :page-size-options="pageSizeOptions"
        @change-page="changeReviewPage"
        @change-page-size="(size: number) => { reviewPagination.page_size = size; fetchReviewChanges(1) }"
      />
    </div>

    <!-- 变更明细 -->
    <Dialog v-model:open="detailOpen">
      <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-5xl max-h-[85vh] p-4 sm:p-6">
        <DialogHeader>
          <DialogTitle>{{ t('upstreamMaintenance.detailTitle', { id: detailRun?.id }) }}</DialogTitle>
        </DialogHeader>
        <div class="space-y-4">
          <div v-if="detailRun?.error_message" class="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
            {{ detailRun.error_message }}
          </div>
          <div class="rounded-lg border border-border overflow-hidden">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{{ t('upstreamMaintenance.columns.kind') }}</TableHead>
                  <TableHead>{{ t('upstreamMaintenance.columns.product') }}</TableHead>
                  <TableHead>{{ t('upstreamMaintenance.columns.sku') }}</TableHead>
                  <TableHead>{{ t('upstreamMaintenance.columns.field') }}</TableHead>
                  <TableHead>{{ t('upstreamMaintenance.columns.change') }}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-if="loadingChanges">
                  <TableCell :colspan="5" class="p-0">
                    <TableSkeleton :columns="5" :rows="4" />
                  </TableCell>
                </TableRow>
                <TableRow v-else-if="changes.length === 0">
                  <TableCell :colspan="5" class="py-8 text-center text-sm text-muted-foreground">{{ t('upstreamMaintenance.noChanges') }}</TableCell>
                </TableRow>
                <TableRow v-for="change in changes" v-else :key="change.id">
                  <TableCell class="text-sm">{{ kindLabel(change.kind) }}</TableCell>
                  <TableCell class="text-xs text-muted-foreground">
                    <span class="font-mono">#{{ change.upstream_product_id }}</span>
                    <span v-if="change.local_product_id" class="ml-1">→ #{{ change.local_product_id }}</span>
                  </TableCell>
                  <TableCell class="text-xs text-muted-foreground">
                    <span v-if="change.upstream_sku_id" class="font-mono">#{{ change.upstream_sku_id }}</span>
                    <span v-else>-</span>
                  </TableCell>
                  <TableCell class="text-xs font-mono text-muted-foreground">{{ change.field }}</TableCell>
                  <TableCell class="text-xs">
                    <span class="font-mono">{{ change.old_value || '-' }}</span>
                    <span class="mx-1 text-muted-foreground">→</span>
                    <span class="font-mono">{{ change.new_value || '-' }}</span>
                    <span v-if="change.message" class="ml-2 text-muted-foreground">{{ change.message }}</span>
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </div>
          <ListPagination
            :page="changePagination.page"
            :total-page="changePagination.total_page"
            :total="changePagination.total"
            :page-size="changePagination.page_size"
            :page-size-options="[50, 100, 200]"
            @change-page="changeDetailPage"
            @change-page-size="(size: number) => { changePagination.page_size = size; if (detailRun) fetchChanges(detailRun, 1) }"
          />
        </div>
      </DialogScrollContent>
    </Dialog>

    <!-- 新品导入 -->
    <Dialog v-model:open="importDialogOpen">
      <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-lg p-4 sm:p-6">
        <DialogHeader>
          <DialogTitle>{{ t('upstreamMaintenance.newProducts.importTitle') }}</DialogTitle>
        </DialogHeader>
        <div class="space-y-4">
          <div class="rounded-lg border border-border bg-muted/30 px-3 py-2 text-sm">
            <span class="text-muted-foreground">#{{ importTarget?.upstream_product_id }}</span>
            <span class="ml-2">{{ importTarget?.title || '-' }}</span>
          </div>
          <div class="flex items-center gap-2">
            <Switch id="new-product-auto-create" v-model="importAutoCreate" />
            <Label for="new-product-auto-create" class="text-xs font-medium text-muted-foreground cursor-pointer">{{ t('upstreamMaintenance.newProducts.autoCreate') }}</Label>
          </div>
          <div v-if="!importAutoCreate">
            <label class="mb-1.5 block text-xs font-medium text-muted-foreground">{{ t('upstreamMaintenance.newProducts.localCategory') }}</label>
            <Select v-model="importCategoryId">
              <SelectTrigger class="h-9 w-full"><SelectValue :placeholder="t('upstreamMaintenance.newProducts.selectCategory')" /></SelectTrigger>
              <SelectContent>
                <SelectItem value="__none__">{{ t('productMappings.import.noCategory') }}</SelectItem>
                <SelectItem v-for="item in categoryOptions" :key="item.id" :value="String(item.id)" :class="item.depth > 0 ? 'pl-6' : ''">
                  {{ item.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="flex justify-end gap-2 pt-2">
            <Button variant="outline" @click="importDialogOpen = false">{{ t('admin.common.cancel') }}</Button>
            <Button :disabled="importing" @click="handleImportNew">{{ importing ? t('productMappings.import.importing') : t('upstreamMaintenance.newProducts.import') }}</Button>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>
  </div>
</template>
