<template>
  <!-- 收银台：与 checkout 收银台同款布局（居中卡片 + 金额头部 + 钱包按钮 + 卡表单 + 安全提示），按访问域名展示品牌 -->
  <div class="min-h-screen bg-[#f0f2f5] font-sans dark:bg-dark-950 sm:flex sm:items-center sm:justify-center sm:py-8" data-testid="stripe-cashier">
    <div class="mx-auto flex min-h-screen w-full max-w-[500px] flex-col overflow-hidden bg-white shadow-[0_4px_12px_rgba(0,0,0,0.08)] dark:bg-dark-900 sm:min-h-0 sm:rounded-xl">
      <div class="flex items-center gap-2 px-5 pt-5" data-testid="stripe-cashier-brand">
        <img v-if="siteLogo" :src="siteLogo" alt="" class="h-7 w-7 rounded object-contain" />
        <span class="truncate text-sm font-semibold text-gray-900 dark:text-white">{{ siteName }}</span>
      </div>

      <div v-if="loading" class="flex flex-1 items-center justify-center py-20">
        <div class="h-8 w-8 animate-spin rounded-full border-4 border-gray-900 border-t-transparent dark:border-white dark:border-t-transparent"></div>
      </div>

      <div v-else-if="initError" class="flex flex-1 flex-col items-center px-5 py-12 text-center">
        <div class="mb-4 flex h-16 w-16 items-center justify-center rounded-full bg-red-100 dark:bg-red-900/30">
          <Icon name="exclamationCircle" size="xl" class="text-red-500" />
        </div>
        <h3 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('payment.stripeLoadFailed') }}</h3>
        <p class="mt-2 text-sm text-gray-500 dark:text-gray-400">{{ initError }}</p>
        <button class="mt-6 rounded-[10px] border border-gray-200 px-6 py-2 text-sm text-gray-700 dark:border-dark-600 dark:text-gray-200" @click="router.push('/purchase')">
          {{ t('payment.result.backToRecharge') }}
        </button>
      </div>

      <template v-else>
        <!-- 金额头部 -->
        <div v-if="order" class="border-b border-gray-100 bg-gradient-to-br from-white to-[#f8faff] px-5 py-10 text-center dark:border-dark-700 dark:from-dark-900 dark:to-dark-800">
          <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('payment.cashier.paymentAmount') }}</p>
          <p class="mt-2 text-4xl font-extrabold text-[#1a1a1a] dark:text-white" data-testid="stripe-cashier-amount">{{ formatGatewayAmount(order.pay_amount) }}</p>
          <p v-if="order.out_trade_no" class="mt-2 text-xs text-gray-400 dark:text-gray-500">{{ t('payment.cashier.orderId', { id: order.out_trade_no }) }}</p>
        </div>

        <div class="flex flex-1 flex-col gap-4 p-5">
        <!-- 微信二维码展示 -->
        <template v-if="wechatQrUrl">
          <div class="rounded-xl border border-gray-100 p-6 dark:border-dark-700">
            <div class="flex flex-col items-center space-y-4">
              <p class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('payment.qr.scanWxpay') }}</p>
              <div class="relative rounded-lg border-2 border-[#2BB741] bg-green-50 p-4 dark:border-[#2BB741]/70 dark:bg-green-950/20">
                <img :src="wechatQrUrl" alt="WeChat Pay QR" class="h-56 w-56 rounded" />
                <div class="pointer-events-none absolute inset-0 flex items-center justify-center">
                  <span class="rounded-full bg-[#2BB741] p-2 shadow ring-2 ring-white">
                    <svg class="h-5 w-5 text-white" viewBox="0 0 24 24" fill="currentColor"><path d="M8.691 2.188C3.891 2.188 0 5.476 0 9.53c0 2.212 1.17 4.203 3.002 5.55a.59.59 0 0 1 .213.665l-.39 1.48c-.019.07-.048.141-.048.213 0 .163.13.295.29.295a.326.326 0 0 0 .167-.054l1.903-1.114a.864.864 0 0 1 .717-.098 10.16 10.16 0 0 0 2.837.403c.276 0 .543-.027.811-.05-.857-2.578.157-4.972 1.932-6.446 1.703-1.415 3.882-1.98 5.853-1.838-.576-3.583-4.196-6.348-8.596-6.348zM5.785 5.991c.642 0 1.162.529 1.162 1.18a1.17 1.17 0 0 1-1.162 1.178A1.17 1.17 0 0 1 4.623 7.17c0-.651.52-1.18 1.162-1.18zm5.813 0c.642 0 1.162.529 1.162 1.18a1.17 1.17 0 0 1-1.162 1.178 1.17 1.17 0 0 1-1.162-1.178c0-.651.52-1.18 1.162-1.18zm3.636 4.35c-2.084 0-3.993.672-5.363 1.844-1.188.982-2.004 2.308-2.004 3.862 0 1.207.546 2.355 1.483 3.285.114.113.238.213.358.321l-.105.42c-.021.084-.042.17-.042.253 0 .168.126.258.282.258.065 0 .126-.025.18-.058l1.27-.765a.69.69 0 0 1 .58-.086c.96.282 1.99.437 3.043.437 2.633 0 5.03-.972 6.4-2.5.782-.87 1.258-1.901 1.258-3.006 0-3.328-3.325-6.006-7.34-6.006zm-3.21 3.09c.52 0 .94.429.94.957a.949.949 0 0 1-.94.955.949.949 0 0 1-.94-.955c0-.528.42-.957.94-.957zm4.739 0c.52 0 .94.429.94.957a.949.949 0 0 1-.94.955.949.949 0 0 1-.94-.955c0-.528.42-.957.94-.957z"/></svg>
                  </span>
                </div>
              </div>
              <p class="text-center text-sm text-gray-500 dark:text-gray-400">{{ t('payment.qr.scanWxpayHint') }}</p>
            </div>
          </div>
          <div class="rounded-xl bg-gray-50 p-4 text-center dark:bg-dark-800">
            <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('payment.qr.waitingPayment') }}</p>
          </div>
        </template>

          <!-- 支付宝跳转状态 -->
          <template v-else-if="redirecting">
            <div class="flex flex-col items-center space-y-4 py-8">
              <div class="h-10 w-10 animate-spin rounded-full border-4 border-[#00AEEF] border-t-transparent"></div>
              <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('payment.qr.payInNewWindowHint') }}</p>
            </div>
          </template>

          <!-- 成功状态 -->
          <template v-else-if="stripeSuccess">
            <div class="flex flex-col items-center gap-3 py-8 text-center">
              <div class="flex h-16 w-16 items-center justify-center rounded-full bg-green-100 dark:bg-green-900/30">
                <Icon name="check" size="lg" class="text-green-500" />
              </div>
              <p class="text-lg font-bold text-gray-900 dark:text-white">{{ t('payment.result.success') }}</p>
              <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('payment.stripeSuccessProcessing') }}</p>
            </div>
          </template>

          <!-- 卡表单：Apple Pay / Google Pay 一键按钮在上，卡表单在下 -->
          <template v-else-if="showPaymentElement">
            <div v-show="walletAvailable" id="stripe-express-checkout" class="min-h-[48px]" data-testid="stripe-express-checkout"></div>
            <div v-if="walletAvailable" class="flex items-center gap-3 text-xs text-gray-400 dark:text-gray-500">
              <span class="h-px flex-1 bg-gray-200 dark:bg-dark-700"></span>
              {{ t('payment.cashier.walletDivider') }}
              <span class="h-px flex-1 bg-gray-200 dark:bg-dark-700"></span>
            </div>
            <div id="stripe-payment-element" class="min-h-[200px]"></div>
            <p v-if="stripeError" class="text-[13px] text-red-500">{{ stripeError }}</p>
            <button
              class="h-12 w-full rounded-[10px] bg-[#1a1a1a] text-base font-semibold text-white transition-opacity disabled:cursor-not-allowed disabled:opacity-50 dark:bg-white dark:text-[#1a1a1a]"
              :disabled="stripeSubmitting || !stripeReady"
              data-testid="stripe-cashier-pay"
              @click="handleGenericPay"
            >
              <span v-if="stripeSubmitting" class="flex items-center justify-center gap-2">
                <span class="h-4 w-4 animate-spin rounded-full border-2 border-current border-t-transparent"></span>
                {{ t('common.processing') }}
              </span>
              <span v-else-if="order">{{ t('payment.cashier.payAmount', { amount: formatGatewayAmount(order.pay_amount) }) }}</span>
              <span v-else>{{ t('payment.stripePay') }}</span>
            </button>
          </template>

          <!-- 错误状态 -->
          <p v-if="stripeError && !showPaymentElement" class="text-[13px] text-red-500">{{ stripeError }}</p>

          <div class="flex items-center gap-2 rounded-[10px] bg-[#f5f7fb] px-3 py-2.5 text-xs leading-snug text-[#5a6472] dark:bg-dark-800 dark:text-gray-400">
            <svg class="h-4 w-4 shrink-0 fill-[#6b7a99] dark:fill-gray-500" viewBox="0 0 24 24" aria-hidden="true">
              <path d="M12 2 4 5v6c0 5 3.4 9.4 8 11 4.6-1.6 8-6 8-11V5l-8-3Zm0 4.2a2.8 2.8 0 0 1 2.8 2.8v1.2h.4a1 1 0 0 1 1 1v4.6a1 1 0 0 1-1 1H8.8a1 1 0 0 1-1-1V11.2a1 1 0 0 1 1-1h.4V9A2.8 2.8 0 0 1 12 6.2Zm0 1.6A1.2 1.2 0 0 0 10.8 9v1.2h2.4V9A1.2 1.2 0 0 0 12 7.8Z" />
            </svg>
            {{ t('payment.cashier.secureNote') }}
          </div>

          <button v-if="!stripeSuccess" class="text-center text-xs text-gray-400 underline-offset-2 hover:underline dark:text-gray-500" @click="router.push('/purchase')">
            {{ t('payment.cashier.back') }}
          </button>
        </div>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, nextTick, onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { usePaymentStore } from '@/stores/payment'
import { useAppStore } from '@/stores/app'
import { paymentAPI } from '@/api/payment'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { isMobileDevice } from '@/utils/device'
import { formatPaymentAmount, normalizePaymentCurrency } from '@/components/payment/currency'
import { PAYMENT_RECOVERY_STORAGE_KEY, readPaymentRecoverySnapshot } from '@/components/payment/paymentFlow'
import type { PaymentOrder } from '@/types/payment'
import type { Appearance, Stripe, StripeElements } from '@stripe/stripe-js'
import Icon from '@/components/icons/Icon.vue'

const i18n = useI18n()
const { t } = i18n
const route = useRoute()
const router = useRouter()
const paymentStore = usePaymentStore()

const appStore = useAppStore()
// 收银台品牌：站点设置已按访问域名解析（多域名品牌）
const siteName = computed(() => appStore.siteName)
const siteLogo = computed(() => appStore.siteLogo)

const loading = ref(true)
const initError = ref('')
const stripeError = ref('')
const stripeSubmitting = ref(false)
const stripeSuccess = ref(false)
const stripeReady = ref(false)
const order = ref<PaymentOrder | null>(null)
const currency = ref('CNY')
const wechatQrUrl = ref('')
const redirecting = ref(false)
const showPaymentElement = ref(false)
// Apple Pay / Google Pay 一键按钮在当前设备可用时才显示
const walletAvailable = ref(false)

let disposed = false
let stripeInstance: Stripe | null = null
let elementsInstance: StripeElements | null = null
let redirectTimer: ReturnType<typeof setTimeout> | null = null

onMounted(async () => {
  const orderId = Number(route.query.order_id)
  const method = String(route.query.method || '')
  const resumeToken = typeof route.query.resume_token === 'string' ? route.query.resume_token : undefined
  // client_secret 只从本浏览器下单时写入的恢复快照读取，且快照订单必须与 URL 订单一致：
  // 不信任 URL 中的 client_secret，避免页面展示的订单与实际收款的 PaymentIntent 被拼接错绑。
  const restored = typeof window !== 'undefined'
    ? readPaymentRecoverySnapshot(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY), { resumeToken })
    : null
  const clientSecret = orderId && restored?.orderId === orderId ? restored.clientSecret : ''

  if (!orderId || !clientSecret) {
    loading.value = false
    initError.value = t('payment.stripeMissingParams')
    return
  }

  try {
    currency.value = normalizePaymentCurrency(restored?.currency)
    const res = await paymentAPI.getOrder(orderId)
    order.value = res.data
    if (res.data.currency) {
      currency.value = normalizePaymentCurrency(res.data.currency)
    }

    // 多个 Stripe 账户时必须用创建该订单的账户公钥，否则 Stripe.js 找不到这个 PaymentIntent；
    // 老快照没有该字段时退回站点配置的公钥（按当前域名解析）。
    let publishableKey = restored?.publishableKey || ''
    if (!publishableKey) {
      await paymentStore.fetchConfig()
      publishableKey = paymentStore.config?.stripe_publishable_key || ''
    }
    if (!publishableKey) { initError.value = t('payment.stripeNotConfigured'); return }

    const { loadStripe } = await import('@stripe/stripe-js/pure')
    const stripe = await loadStripe(publishableKey)
    if (disposed) return
    if (!stripe) { initError.value = t('payment.stripeLoadFailed'); return }

    stripeInstance = stripe
    loading.value = false

    // 指定方式直接确认，无需渲染完整 Payment Element
    if (method === 'alipay') {
      await confirmAlipay(stripe, clientSecret, orderId)
    } else if (method === 'wechat_pay') {
      await confirmWechatPay(stripe, clientSecret)
    } else {
      // 未指定方式时渲染完整 Payment Element
      showPaymentElement.value = true
      await nextTick()
      mountPaymentElement(stripe, clientSecret)
    }
  } catch (err: unknown) {
    initError.value = extractI18nErrorMessage(err, t, 'payment.errors', t('payment.stripeLoadFailed'))
  } finally {
    loading.value = false
  }
})

const localeCode = computed(() => {
  const raw = i18n.locale as unknown
  if (typeof raw === 'string') return raw
  if (raw && typeof raw === 'object' && 'value' in raw) {
    return String((raw as { value?: string }).value || '')
  }
  return undefined
})

function formatGatewayAmount(value: number): string {
  return formatPaymentAmount(value, currency.value, localeCode.value)
}

async function confirmAlipay(stripe: Stripe, clientSecret: string, orderId: number) {
  redirecting.value = true
  const returnUrl = window.location.origin + '/payment/result?order_id=' + orderId + '&status=success'
  const { error } = await stripe.confirmAlipayPayment(clientSecret, { return_url: returnUrl })
  if (error) {
    redirecting.value = false
    stripeError.value = error.message || t('payment.result.failed')
  }
  // 无错误时 Stripe 会自动跳转
}

async function confirmWechatPay(stripe: Stripe, clientSecret: string) {
  const { paymentIntent, error } = await (stripe as Stripe & {
    confirmWechatPayPayment: (cs: string, opts: Record<string, unknown>) => Promise<{ paymentIntent?: { status: string; next_action?: { wechat_pay_display_qr_code?: { image_data_url?: string } } }; error?: { message?: string } }>
  }).confirmWechatPayPayment(clientSecret, {
    payment_method_options: { wechat_pay: { client: isMobileDevice() ? 'mobile_web' : 'web' } },
  })

  if (error) {
    stripeError.value = error.message || t('payment.result.failed')
    return
  }

  // 从 next_action 中提取二维码
  const qrData = paymentIntent?.next_action?.wechat_pay_display_qr_code?.image_data_url
  if (qrData) {
    wechatQrUrl.value = qrData
    // 轮询支付完成状态
    startPolling()
  } else if (paymentIntent?.status === 'succeeded') {
    stripeSuccess.value = true
    scheduleClose()
  } else {
    stripeError.value = t('payment.result.failed')
  }
}

// 与 checkout 收银台一致的 Stripe Appearance（暗色模式用 Stripe night 主题）
function cashierAppearance(isDark: boolean): Appearance {
  if (isDark) {
    return { theme: 'night', variables: { borderRadius: '10px', fontSizeBase: '14px' } }
  }
  return {
    theme: 'stripe',
    variables: {
      fontFamily: '-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif',
      colorPrimary: '#409eff',
      colorText: '#1a1a1a',
      colorTextPlaceholder: '#b9b9b9',
      colorDanger: '#ef4444',
      colorBackground: '#ffffff',
      borderRadius: '10px',
      fontSizeBase: '14px',
    },
    rules: {
      '.Input': { border: '1px solid #e5e7eb', boxShadow: 'none', padding: '12px' },
      '.Input:focus': { borderColor: '#409eff', boxShadow: '0 0 0 3px rgba(64, 158, 255, 0.12)' },
      '.Label': { fontSize: '12px', color: '#666666' },
    },
  }
}

function paymentReturnUrl(): string {
  return window.location.origin + '/payment/result?order_id=' + route.query.order_id + '&status=success'
}

function mountPaymentElement(stripe: Stripe, clientSecret: string) {
  if (disposed) return
  const isDark = document.documentElement.classList.contains('dark')
  const elements = stripe.elements({
    clientSecret,
    appearance: cashierAppearance(isDark),
  })
  elementsInstance = elements

  // 钱包一键按钮（Apple Pay / Google Pay）：单独一个按钮，卡表单里不再重复出钱包
  const expressCheckout = elements.create('expressCheckout', {
    paymentMethods: { applePay: 'auto', googlePay: 'auto', link: 'never', paypal: 'never', amazonPay: 'never', klarna: 'never' },
    buttonType: { applePay: 'plain', googlePay: 'plain' },
    buttonHeight: 48,
  })
  expressCheckout.mount('#stripe-express-checkout')
  expressCheckout.on('ready', (event) => {
    walletAvailable.value = !!event?.availablePaymentMethods
  })
  expressCheckout.on('confirm', () => { void confirmElementsPayment() })

  const paymentElement = elements.create('payment', {
    layout: 'tabs',
    paymentMethodOrder: ['alipay', 'wechat_pay', 'card', 'link'],
    wallets: { applePay: 'never', googlePay: 'never' },
  } as Record<string, unknown>)
  paymentElement.mount('#stripe-payment-element')
  paymentElement.on('ready', () => { stripeReady.value = true })
}

async function handleGenericPay() {
  await confirmElementsPayment()
}

// 卡表单「支付」按钮与钱包按钮共用同一个确认流程
async function confirmElementsPayment() {
  if (!stripeInstance || !elementsInstance || stripeSubmitting.value) return
  stripeSubmitting.value = true
  stripeError.value = ''
  try {
    const { error } = await stripeInstance.confirmPayment({
      elements: elementsInstance,
      confirmParams: {
        return_url: paymentReturnUrl(),
      },
      redirect: 'if_required',
    })
    if (error) {
      stripeError.value = error.message || t('payment.result.failed')
    } else {
      stripeSuccess.value = true
      scheduleClose()
    }
  } catch (err: unknown) {
    stripeError.value = extractI18nErrorMessage(err, t, 'payment.errors', t('payment.result.failed'))
  } finally {
    stripeSubmitting.value = false
  }
}

let pollTimer: ReturnType<typeof setInterval> | null = null

function startPolling() {
  const orderId = Number(route.query.order_id)
  if (!orderId || disposed) return
  pollTimer = setInterval(async () => {
    const o = await paymentStore.pollOrderStatus(orderId)
    if (!o) return
    if (o.status === 'COMPLETED' || o.status === 'PAID') {
      if (pollTimer) { clearInterval(pollTimer); pollTimer = null }
      stripeSuccess.value = true
      wechatQrUrl.value = ''
      scheduleClose()
    }
  }, 3000)
}

function scheduleClose() {
  if (disposed) return
  if (window.opener) {
    redirectTimer = setTimeout(() => { window.close() }, 2000)
  } else {
    redirectTimer = setTimeout(() => {
      router.push({ path: '/payment/result', query: { order_id: String(route.query.order_id || ''), status: 'success' } })
    }, 2000)
  }
}

onUnmounted(() => {
  disposed = true
  if (redirectTimer) clearTimeout(redirectTimer)
  if (pollTimer) clearInterval(pollTimer)
})
</script>
