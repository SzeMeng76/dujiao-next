<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AdminSiteConnection } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Dialog, DialogScrollContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import TableSkeleton from '@/components/TableSkeleton.vue'
import ListPagination from '@/components/ListPagination.vue'
import { useListRefresh, type ListFetchOptions } from '@/composables/useListRefresh'
import { notifyError } from '@/utils/notify'
import { formatDate } from '@/utils/format'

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

const { t } = useI18n()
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

const pageSizeOptions = [10, 20, 50, 100]

const fetchConnections = async () => {
  try {
    const res = await adminAPI.getSiteConnections({ page: 1, page_size: 200 })
    connections.value = res.data.data || []
  } catch {
    connections.value = []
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

const handleFilterChange = () => fetchRuns(1)
const changePage = (page: number) => fetchRuns(page)
const changePageSize = (size: number) => {
  if (size === pagination.page_size) return
  pagination.page_size = size
  fetchRuns(1)
}
const changeDetailPage = (page: number) => {
  if (detailRun.value) fetchChanges(detailRun.value, page)
}
const refresh = () => refreshList(() => fetchRuns(1, { preserveRows: true }))

const connectionName = (id: number) => connections.value.find((c) => c.id === id)?.name || `#${id}`

const statusClass = (status: string) => {
  if (status === 'success') return 'text-emerald-700 bg-emerald-50 border-emerald-200'
  if (status === 'failed') return 'text-red-700 bg-red-50 border-red-200'
  return 'text-amber-700 bg-amber-50 border-amber-200'
}

const kindLabel = (kind: string) => t(`upstreamMaintenance.kinds.${kind}`, kind)

onMounted(() => {
  fetchConnections()
  fetchRuns(1)
})
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <h1 class="text-2xl font-semibold">{{ t('upstreamMaintenance.title') }}</h1>
      <Button variant="outline" :disabled="refreshing" @click="refresh">{{ t('upstreamMaintenance.refresh') }}</Button>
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
        <Select v-model="filters.status" @update:modelValue="handleFilterChange">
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

    <div class="rounded-xl border border-border bg-card shadow-sm">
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
  </div>
</template>
