<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import QRCode from 'qrcode'
import { Download, X } from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import { buildShareFileName, displayHost, wrapText } from '../../utils/productShare'

/**
 * 商品分享海报：把商品图、标题、价格与购买二维码合成一张 PNG 供保存转发。
 *
 * 用 canvas 在浏览器内绘制，不经过后端，也不上传任何数据。
 * 商品图跨域时可能污染画布导致导出失败，此时降级为纯色占位继续出图（海报仍可用），
 * 而不是整个功能报错。
 */

const props = defineProps<{
  visible: boolean
  productTitle: string
  priceDisplay: string
  priceNote?: string
  imageUrl?: string
  siteName?: string
  siteIconUrl?: string
  siteHost?: string
  /** 二维码内容：商品购买链接 */
  link: string
}>()

const emit = defineEmits<{
  'update:visible': [value: boolean]
}>()

const { t } = useI18n()

const POSTER_WIDTH = 750
const PADDING = 48
const QR_SIZE = 168

const posterUrl = ref('')
const rendering = ref(false)
const renderFailed = ref(false)

const close = () => emit('update:visible', false)

const host = computed(() => props.siteHost || displayHost(props.link))

const loadImage = (src: string): Promise<HTMLImageElement | null> =>
  new Promise((resolve) => {
    if (!src) return resolve(null)
    const image = new Image()
    image.crossOrigin = 'anonymous'
    image.onload = () => resolve(image)
    image.onerror = () => resolve(null)
    image.src = src
  })

/** 按 cover 方式把图片铺满目标矩形并居中裁切。 */
const drawCover = (
  ctx: CanvasRenderingContext2D,
  image: HTMLImageElement,
  x: number,
  y: number,
  width: number,
  height: number,
) => {
  const ratio = Math.max(width / image.width, height / image.height)
  const drawWidth = image.width * ratio
  const drawHeight = image.height * ratio
  ctx.drawImage(image, x + (width - drawWidth) / 2, y + (height - drawHeight) / 2, drawWidth, drawHeight)
}

/** 按 contain 方式完整显示图片（等比缩放居中，不裁切）。 */
const drawContain = (
  ctx: CanvasRenderingContext2D,
  image: HTMLImageElement,
  x: number,
  y: number,
  width: number,
  height: number,
) => {
  const ratio = Math.min(width / image.width, height / image.height)
  const drawWidth = image.width * ratio
  const drawHeight = image.height * ratio
  ctx.drawImage(image, x + (width - drawWidth) / 2, y + (height - drawHeight) / 2, drawWidth, drawHeight)
}

const render = async () => {
  rendering.value = true
  renderFailed.value = false
  try {
    const [productImage, iconImage] = await Promise.all([
      loadImage(props.imageUrl || ''),
      loadImage(props.siteIconUrl || ''),
    ])

    const measureCanvas = document.createElement('canvas').getContext('2d')
    if (!measureCanvas) throw new Error('canvas unavailable')

    const titleFont = 'bold 40px sans-serif'
    const titleWidth = POSTER_WIDTH - PADDING * 2
    const titleLines = wrapText(props.productTitle, titleWidth, (value: string) => {
      measureCanvas.font = titleFont
      return measureCanvas.measureText(value).width
    })

    // 商品图区块按原图比例排版（800x600 的图就是 4:3），不再固定近方形框内裁切
    const imageWidth = POSTER_WIDTH - PADDING * 2
    const naturalRatio = productImage ? productImage.width / productImage.height : 4 / 3
    const imageHeight = Math.round(
      Math.min(Math.max(imageWidth / naturalRatio, imageWidth * 0.5), imageWidth * 1.1),
    )
    const titleBlockHeight = titleLines.length * 52
    const footerStart = PADDING + 84 + imageHeight + 32 + titleBlockHeight + (props.priceNote ? 34 : 0) + 28
    // 底部的价格 / 二维码区固定高度，留出二维码整体高度
    const posterHeight = footerStart + QR_SIZE + 56 + PADDING

    const canvas = document.createElement('canvas')
    canvas.width = POSTER_WIDTH
    canvas.height = posterHeight
    const ctx = canvas.getContext('2d')
    if (!ctx) throw new Error('canvas unavailable')

    // 背景与圆角卡片
    ctx.fillStyle = '#eef2ff'
    ctx.fillRect(0, 0, POSTER_WIDTH, posterHeight)
    ctx.fillStyle = '#ffffff'
    const cardX = 24
    const cardY = 24
    const cardWidth = POSTER_WIDTH - cardX * 2
    const cardHeight = posterHeight - cardY * 2
    const radius = 32
    ctx.beginPath()
    ctx.roundRect(cardX, cardY, cardWidth, cardHeight, radius)
    ctx.fill()

    // 站点标识
    let headerX = PADDING
    if (iconImage) {
      ctx.save()
      ctx.beginPath()
      ctx.arc(headerX + 20, 24 + PADDING + 20, 20, 0, Math.PI * 2)
      ctx.clip()
      drawCover(ctx, iconImage, headerX, 24 + PADDING, 40, 40)
      ctx.restore()
      headerX += 56
    }
    ctx.fillStyle = '#1f2937'
    ctx.font = 'bold 30px sans-serif'
    ctx.textBaseline = 'middle'
    ctx.fillText(props.siteName || host.value, headerX, 24 + PADDING + 20)

    // 商品图（居中方块 + 圆角）
    const imageX = PADDING
    const imageY = 24 + PADDING + 84
    ctx.save()
    ctx.beginPath()
    ctx.roundRect(imageX, imageY, imageWidth, imageHeight, 24)
    ctx.clip()
    if (productImage) {
      ctx.fillStyle = '#f3f4f6'
      ctx.fillRect(imageX, imageY, imageWidth, imageHeight)
      drawContain(ctx, productImage, imageX, imageY, imageWidth, imageHeight)
    } else {
      ctx.fillStyle = '#e5e7eb'
      ctx.fillRect(imageX, imageY, imageWidth, imageHeight)
    }
    ctx.restore()

    // 标题
    ctx.textBaseline = 'alphabetic'
    ctx.fillStyle = '#111827'
    ctx.font = titleFont
    let cursorY = imageY + imageHeight + 64
    for (const line of titleLines) {
      ctx.fillText(line, PADDING, cursorY)
      cursorY += 52
    }

    // 价格说明
    if (props.priceNote) {
      ctx.fillStyle = '#6b7280'
      ctx.font = '26px sans-serif'
      ctx.fillText(props.priceNote, PADDING, cursorY + 8)
      cursorY += 34
    }

    // 二维码
    const qrDataUrl = await QRCode.toDataURL(props.link, {
      width: QR_SIZE * 2,
      margin: 1,
      color: { dark: '#111827', light: '#ffffff' },
    })
    const qrImage = await loadImage(qrDataUrl)
    const qrX = POSTER_WIDTH - PADDING - QR_SIZE
    const qrY = footerStart
    if (qrImage) ctx.drawImage(qrImage, qrX, qrY, QR_SIZE, QR_SIZE)

    // 价格（左侧，与二维码同一行）
    ctx.fillStyle = '#111827'
    ctx.font = 'bold 52px sans-serif'
    ctx.textBaseline = 'top'
    ctx.fillText(props.priceDisplay, PADDING, qrY + 4)

    ctx.fillStyle = '#6b7280'
    ctx.font = '26px sans-serif'
    ctx.fillText(t('productPoster.scanHint'), PADDING, qrY + 72)
    ctx.fillStyle = '#9ca3af'
    ctx.font = '24px sans-serif'
    ctx.fillText(host.value, PADDING, qrY + 112)
    ctx.fillText(t('productPoster.priceNotice'), PADDING, qrY + 148)

    posterUrl.value = canvas.toDataURL('image/png')
  } catch {
    posterUrl.value = ''
    renderFailed.value = true
  } finally {
    rendering.value = false
  }
}

const savePoster = () => {
  if (!posterUrl.value) return
  const link = document.createElement('a')
  link.href = posterUrl.value
  link.download = buildShareFileName(props.productTitle, 'poster')
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
}

const handleKeydown = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && props.visible) close()
}

watch(
  () => props.visible,
  async (visible) => {
    if (visible) {
      document.addEventListener('keydown', handleKeydown)
      await nextTick()
      void render()
    } else {
      document.removeEventListener('keydown', handleKeydown)
      posterUrl.value = ''
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => document.removeEventListener('keydown', handleKeydown))
</script>

<template>
  <Teleport to="body">
    <Transition name="poster-fade">
      <div
        v-if="visible"
        class="fixed inset-0 z-[120] flex items-center justify-center bg-black/60 p-4 backdrop-blur-sm"
        role="dialog"
        aria-modal="true"
        @click.self="close"
      >
        <div class="flex max-h-[92vh] w-full max-w-md flex-col overflow-hidden rounded-2xl border bg-card shadow-2xl">
          <div class="flex shrink-0 items-center justify-between border-b px-5 py-4">
            <h3 class="text-base font-bold text-foreground">{{ t('productPoster.title') }}</h3>
            <button
              type="button"
              class="rounded-lg p-1.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
              :aria-label="t('common.close')"
              @click="close"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <div class="min-h-0 flex-1 overflow-y-auto p-5">
            <div v-if="rendering" class="grid min-h-[320px] place-items-center rounded-xl bg-muted">
              <span class="text-sm text-muted-foreground">{{ t('productPoster.rendering') }}</span>
            </div>
            <img
              v-else-if="posterUrl"
              :src="posterUrl"
              :alt="t('productPoster.title')"
              class="w-full rounded-xl border"
            />
            <div v-else-if="renderFailed" class="rounded-xl border border-dashed p-6 text-center">
              <p class="text-sm text-muted-foreground">{{ t('productPoster.renderFailed') }}</p>
              <Button variant="outline" size="sm" class="mt-3" @click="render">
                {{ t('productPoster.retry') }}
              </Button>
            </div>
          </div>

          <div class="shrink-0 border-t px-5 py-4">
            <Button class="w-full gap-1.5 font-semibold" :disabled="!posterUrl" @click="savePoster">
              <Download class="h-4 w-4" />
              {{ t('productPoster.saveImage') }}
            </Button>
            <p class="mt-2 text-center text-xs text-muted-foreground">{{ t('productPoster.saveHint') }}</p>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.poster-fade-enter-active,
.poster-fade-leave-active {
  transition: opacity 0.18s ease;
}

.poster-fade-enter-from,
.poster-fade-leave-to {
  opacity: 0;
}
</style>
