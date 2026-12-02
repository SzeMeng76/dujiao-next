<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import QRCode from 'qrcode'
import { Copy, Download, QrCode, Share2 } from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import { toast } from '../../composables/useToast'
import { copyText } from '../../utils/clipboard'
import { buildShareFileName } from '../../utils/productShare'
import ProductSharePoster from './ProductSharePoster.vue'

/**
 * 商品购买二维码卡片：展示当前商品购买链接的二维码，提供保存二维码、
 * 复制购买链接与打开分享海报三个动作。
 *
 * 二维码在浏览器内生成，不依赖后端接口，也不上传任何数据。
 */

const props = defineProps<{
  productTitle: string
  /** 商品购买链接（含推广码时由调用方拼好传入） */
  link: string
  priceDisplay?: string
  priceNote?: string
  imageUrl?: string
  siteName?: string
  siteIconUrl?: string
}>()

const { t } = useI18n()

const qrDataUrl = ref('')
const showPoster = ref(false)
const copied = ref(false)

const renderQrCode = async () => {
  if (!props.link) {
    qrDataUrl.value = ''
    return
  }
  try {
    qrDataUrl.value = await QRCode.toDataURL(props.link, {
      width: 240,
      margin: 1,
      color: { dark: '#111827', light: '#ffffff' },
    })
  } catch {
    qrDataUrl.value = ''
  }
}

watch(() => props.link, () => void renderQrCode(), { immediate: true })

const saveQrCode = () => {
  if (!qrDataUrl.value) return
  const anchor = document.createElement('a')
  anchor.href = qrDataUrl.value
  anchor.download = buildShareFileName(props.productTitle, 'qrcode')
  document.body.appendChild(anchor)
  anchor.click()
  document.body.removeChild(anchor)
}

const copyLink = async () => {
  if (!props.link) return
  try {
    await copyText(props.link)
    copied.value = true
    window.setTimeout(() => {
      copied.value = false
    }, 1500)
    toast.success(t('productShare.linkCopied'))
  } catch {
    toast.error(t('productShare.linkCopyFailed'))
  }
}

const displayLink = computed(() => props.link.replace(/^https?:\/\//, ''))
</script>

<template>
  <section class="theme-float rounded-[22px] bg-card p-5 md:rounded-[28px] md:p-6">
    <div class="flex flex-col gap-4 sm:flex-row sm:items-start sm:gap-5">
      <div class="shrink-0 self-start rounded-xl border bg-white p-2">
        <img
          v-if="qrDataUrl"
          :src="qrDataUrl"
          :alt="t('productShare.qrTitle')"
          class="h-[112px] w-[112px]"
        />
        <div v-else class="grid h-[112px] w-[112px] place-items-center text-muted-foreground">
          <QrCode class="h-8 w-8" aria-hidden="true" />
        </div>
      </div>

      <div class="min-w-0 flex-1">
        <h2 class="text-sm font-bold text-foreground">{{ t('productShare.qrTitle') }}</h2>
        <p class="mt-1 text-xs leading-relaxed text-muted-foreground">{{ t('productShare.qrDesc') }}</p>

        <div class="mt-3 flex flex-wrap gap-2">
          <Button variant="outline" size="sm" class="gap-1.5 font-semibold" :disabled="!qrDataUrl" @click="saveQrCode">
            <Download class="h-3.5 w-3.5" />
            {{ t('productShare.saveQr') }}
          </Button>
          <Button variant="outline" size="sm" class="gap-1.5 font-semibold" :disabled="!link" @click="copyLink">
            <Copy class="h-3.5 w-3.5" />
            {{ copied ? t('productShare.linkCopiedShort') : t('productShare.copyLink') }}
          </Button>
          <Button variant="outline" size="sm" class="gap-1.5 font-semibold" @click="showPoster = true">
            <Share2 class="h-3.5 w-3.5" />
            {{ t('productShare.poster') }}
          </Button>
        </div>

        <p class="mt-3 truncate rounded-lg bg-secondary/60 px-2.5 py-1.5 font-mono text-[11px] text-muted-foreground">
          {{ displayLink }}
        </p>
        <p class="mt-2 text-[11px] text-muted-foreground">{{ t('productShare.mobileHint') }}</p>
      </div>
    </div>

    <ProductSharePoster
      v-model:visible="showPoster"
      :product-title="productTitle"
      :price-display="priceDisplay || ''"
      :price-note="priceNote"
      :image-url="imageUrl"
      :site-name="siteName"
      :site-icon-url="siteIconUrl"
      :link="link"
    />
  </section>
</template>
