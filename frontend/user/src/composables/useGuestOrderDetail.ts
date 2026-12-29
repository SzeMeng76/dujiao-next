import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { guestOrderAPI } from '../api'
import { debounceAsync } from '../utils/debounce'
import { clearGuestOrderAuth, loadGuestOrderAuth, saveGuestOrderAuth } from '../utils/guestOrderAuth'
import { resolveGuestOrderDetailViewState } from '../utils/guestOrderDetailState'
import { isOrderStatusPollable } from '../utils/status'
import { useAppStore } from '../stores/app'
import TurnstileCaptcha from '../components/captcha/TurnstileCaptcha.vue'
import { useOrderDisplayHelpers } from './useOrderDisplayHelpers'

const POLL_INTERVAL_MS = 5000

/**
 * 游客订单详情逻辑（classic + vault 共用）。
 */
export function useGuestOrderDetail() {
  const route = useRoute()
  const router = useRouter()
  const { t } = useI18n()
  const appStore = useAppStore()

  const loading = ref(true)
  const order = ref<any>(null)
  const authError = ref('')
  const auth = ref({
    email: '',
    order_password: '',
  })
  const fulfillmentDownloading = ref(false)
  const lookupResolved = ref(false)
  const pollTimer = ref<number | null>(null)
  let pollInFlight = false

  const helpers = useOrderDisplayHelpers(order)

  const guestTurnstileToken = ref('')
  const guestTurnstileRef = ref<InstanceType<typeof TurnstileCaptcha> | null>(null)
  const captchaConfig = computed(() => appStore.config?.captcha || null)
  const captchaProvider = computed(() => String(captchaConfig.value?.provider || 'none'))
  const lookupCaptchaEnabled = computed(() => !!captchaConfig.value?.scenes?.guest_lookup_order && captchaProvider.value !== 'none')
  const lookupTurnstileSiteKey = computed(() => String(captchaConfig.value?.turnstile?.site_key || ''))

  const handleDownloadFulfillment = async (orderNo: string) => {
    if (fulfillmentDownloading.value) return
    fulfillmentDownloading.value = true
    try {
      const res = await guestOrderAPI.downloadFulfillment(orderNo, {
        email: auth.value.email,
        order_password: auth.value.order_password,
      })
      const blob = new Blob([res.data], { type: 'text/plain; charset=utf-8' })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `fulfillment-${orderNo}.txt`
      a.click()
      URL.revokeObjectURL(url)
    } catch {} finally {
      fulfillmentDownloading.value = false
    }
  }

  const loadSavedAuth = () => {
    auth.value = loadGuestOrderAuth()
  }

  const hasAuth = computed(() => Boolean(auth.value.email && auth.value.order_password))
  const showAuthForm = computed(() => !lookupResolved.value && (!hasAuth.value || authError.value !== ''))
  const viewState = computed(() => resolveGuestOrderDetailViewState({
    loading: loading.value,
    order: order.value,
    showAuthForm: showAuthForm.value,
    lookupCaptchaEnabled: lookupCaptchaEnabled.value && !hasAuth.value,
  }))

  const loadOrder = async (options?: { silent?: boolean }) => {
    const silent = options?.silent === true && order.value !== null
    if (!silent) {
      loading.value = true
    }
    try {
      if (!hasAuth.value) {
        order.value = null
        if (!lookupCaptchaEnabled.value) {
          authError.value = t('guestOrderDetail.authRequired')
        }
        return
      }
      const response = await guestOrderAPI.detail(String(route.params.order_no || '').trim(), {
        email: auth.value.email,
        order_password: auth.value.order_password,
      })
      order.value = response.data.data
      authError.value = ''
    } catch (error) {
      if (!silent) {
        order.value = null
        authError.value = t('guestOrderDetail.authInvalid')
      }
    } finally {
      if (!silent) {
        loading.value = false
      }
    }
  }

  const debouncedLoadOrder = debounceAsync(loadOrder, 300)

  const stopPolling = () => {
    if (pollTimer.value !== null) {
      window.clearInterval(pollTimer.value)
      pollTimer.value = null
    }
  }

  const pollOrder = async () => {
    if (pollInFlight) return
    pollInFlight = true
    try {
      await loadOrder({ silent: true })
    } finally {
      pollInFlight = false
    }
    if (!isOrderStatusPollable(order.value?.status)) {
      stopPolling()
    }
  }

  // 仅邮箱+订单密码查单支持轮询：仅凭订单号的查询接口依赖一次性验证码，不能复用
  const startPolling = () => {
    if (pollTimer.value !== null) return
    if (!hasAuth.value || !isOrderStatusPollable(order.value?.status)) return
    pollTimer.value = window.setInterval(() => {
      void pollOrder()
    }, POLL_INTERVAL_MS)
  }

  const syncPolling = () => {
    if (hasAuth.value && isOrderStatusPollable(order.value?.status)) {
      startPolling()
    } else {
      stopPolling()
    }
  }

  const loadOrderByNoOnly = async () => {
    loading.value = true
    try {
      const response = await guestOrderAPI.lookupByOrderNo(String(route.params.order_no || '').trim(), {
        turnstile_token: guestTurnstileToken.value || undefined,
      })
      order.value = response.data.data
      authError.value = ''
      lookupResolved.value = true
    } catch (error) {
      order.value = null
      authError.value = t('guestOrderDetail.lookupFailed')
      guestTurnstileRef.value?.reset()
      guestTurnstileToken.value = ''
    } finally {
      loading.value = false
    }
  }

  const persistAuth = () => {
    saveGuestOrderAuth({
      email: auth.value.email,
      order_password: auth.value.order_password,
    })
  }

  const handleAuthSubmit = async () => {
    authError.value = ''
    if (!hasAuth.value) {
      authError.value = t('guestOrderDetail.authRequired')
      return
    }
    persistAuth()
    loading.value = true
    await debouncedLoadOrder()
    syncPolling()
  }

  const handleLookupSubmit = async () => {
    authError.value = ''
    if (lookupCaptchaEnabled.value && !guestTurnstileToken.value) {
      authError.value = t('guestOrders.errors.captchaRequired')
      return
    }
    loading.value = true
    await loadOrderByNoOnly()
    syncPolling()
  }

  const clearAuth = () => {
    stopPolling()
    clearGuestOrderAuth()
    auth.value = { email: '', order_password: '' }
    order.value = null
    authError.value = t('guestOrderDetail.authRequired')
  }

  onMounted(() => {
    if (!route.params.order_no) {
      router.push('/guest/orders')
      return
    }
    loadSavedAuth()
    void loadOrder().then(() => syncPolling())
  })

  onUnmounted(() => {
    stopPolling()
    debouncedLoadOrder.cancel()
  })

  return {
    loading,
    order,
    authError,
    auth,
    showAuthForm,
    viewState,
    handleAuthSubmit,
    clearAuth,
    fulfillmentDownloading,
    handleDownloadFulfillment,
    lookupCaptchaEnabled,
    lookupTurnstileSiteKey,
    guestTurnstileToken,
    guestTurnstileRef,
    handleLookupSubmit,
    ...helpers,
  }
}
