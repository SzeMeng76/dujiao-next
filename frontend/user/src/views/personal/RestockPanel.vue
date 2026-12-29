<template>
  <div class="space-y-6">
    <div class="rounded-2xl border bg-card p-7 shadow-sm">
      <PanelHeading :title="t('personalCenter.restock.title')" :description="t('personalCenter.restock.subtitle')" :icon="Bell">
        <template #actions>
          <Badge variant="accent" size="sm">{{ items.length }}</Badge>
        </template>
      </PanelHeading>

      <div v-if="loading" class="py-8 text-center text-sm text-muted-foreground">{{ t('personalCenter.restock.loading') }}</div>

      <div v-else-if="items.length === 0" class="rounded-2xl border border-dashed px-6 py-10 text-center text-sm text-muted-foreground">
        {{ t('personalCenter.restock.empty') }}
      </div>

      <div v-else class="mt-5 space-y-3">
        <div
          v-for="item in items"
          :key="item.id"
          class="flex flex-col gap-3 rounded-2xl border px-4 py-4 sm:flex-row sm:items-center sm:justify-between"
        >
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <RouterLink
                :to="productLink(item)"
                class="truncate text-sm font-semibold hover:underline"
              >
                {{ productTitle(item) }}
              </RouterLink>
              <Badge :variant="item.status === 'notified' ? 'success' : 'accent'" size="sm">
                {{ statusLabel(item.status) }}
              </Badge>
            </div>
            <p v-if="skuTitle(item)" class="mt-1 text-xs text-muted-foreground">{{ skuTitle(item) }}</p>
            <p class="mt-1 text-xs text-muted-foreground">
              {{ t('personalCenter.restock.subscribedAt', { time: formatDate(item.created_at) }) }}
            </p>
          </div>

          <div class="flex shrink-0 items-center gap-2">
            <RouterLink v-if="item.status === 'notified'" :to="productLink(item)">
              <Button class="h-9 px-4 text-xs font-semibold">{{ t('personalCenter.restock.buyNow') }}</Button>
            </RouterLink>
            <Button
              v-else
              variant="outline"
              class="h-9 px-4 text-xs font-semibold"
              :disabled="cancelingId === item.id"
              @click="cancel(item)"
            >
              {{ t('personalCenter.restock.cancel') }}
            </Button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Bell } from 'lucide-vue-next'
import { restockAPI } from '../../api'
import { useLocalized } from '../../composables/useProduct'
import { toast } from '../../composables/useToast'
import PanelHeading from '../../components/shared/PanelHeading.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'

const { t } = useI18n()
const { getLocalizedText } = useLocalized()

const loading = ref(true)
const items = ref<any[]>([])
const cancelingId = ref(0)

const loadItems = async () => {
  loading.value = true
  try {
    const response = await restockAPI.list()
    const payload = response?.data?.data
    items.value = Array.isArray(payload?.items) ? payload.items : []
  } catch {
    items.value = []
  } finally {
    loading.value = false
  }
}

const productLink = (item: any) => {
  const slug = String(item?.product_slug || '').trim()
  return slug ? `/products/${slug}` : '/products'
}

const productTitle = (item: any) => {
  const title = getLocalizedText(item?.product_title)
  if (title) return title
  return String(item?.product_slug || '-')
}

const skuTitle = (item: any) => {
  const text = getLocalizedText(item?.sku_title)
  if (text) return text
  return String(item?.sku_code || '')
}

const statusLabel = (status: string) => {
  if (status === 'notified') return t('personalCenter.restock.statusNotified')
  if (status === 'pending') return t('personalCenter.restock.statusPending')
  return status
}

const formatDate = (raw?: string) => {
  if (!raw) return '-'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  return date.toLocaleString()
}

const cancel = async (item: any) => {
  if (!item?.id || cancelingId.value) return
  cancelingId.value = item.id
  try {
    await restockAPI.unsubscribe(item.id)
    items.value = items.value.filter((row) => row.id !== item.id)
    toast.success(t('personalCenter.restock.canceled'))
  } catch (error) {
    toast.error(error instanceof Error ? error.message : t('personalCenter.restock.cancelFailed'))
  } finally {
    cancelingId.value = 0
  }
}

onMounted(() => {
  void loadItems()
})
</script>
