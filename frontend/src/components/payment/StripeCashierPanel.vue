<template>
  <!-- 收银台支付方式（对齐 checkout 收银台）：选 Apple Pay 只出 Apple Pay 按钮，选 Google Pay 只出 Google Pay 按钮，选银行卡出卡表单 -->
  <div class="flex flex-col gap-4" data-testid="stripe-cashier-panel">
    <p class="text-xs uppercase tracking-wider text-gray-400 dark:text-gray-500">{{ t('openPay.selectMethod') }}</p>

    <div class="flex flex-col gap-3">
      <button
        v-for="m in methods"
        :key="m.key"
        type="button"
        class="flex items-center gap-4 rounded-xl border-2 px-4 py-3.5 text-left transition-colors"
        :class="selected === m.key
          ? 'border-[#1a1a1a] bg-gray-50 dark:border-white dark:bg-dark-800'
          : 'border-gray-100 hover:bg-gray-50 dark:border-dark-700 dark:hover:bg-dark-800'"
        :data-testid="`stripe-method-${m.key}`"
        @click="select(m.key)"
      >
        <span class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-white dark:bg-dark-700" v-html="m.icon"></span>
        <span class="min-w-0 flex-1">
          <span class="block text-base font-semibold text-gray-900 dark:text-white">{{ m.name }}</span>
          <span class="block text-xs text-gray-500 dark:text-gray-400">{{ m.hint }}</span>
        </span>
        <span
          class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full border-2"
          :class="selected === m.key ? 'border-[#1a1a1a] bg-[#1a1a1a] dark:border-white dark:bg-white' : 'border-gray-300 dark:border-dark-500'"
        >
          <span v-if="selected === m.key" class="h-2 w-2 rounded-full bg-white dark:bg-dark-900"></span>
        </span>
      </button>
    </div>

    <div v-if="initError" class="py-4 text-center text-sm text-red-500">{{ initError }}</div>

    <template v-else>
      <!-- 钱包：只挂本次选中的那一个钱包按钮 -->
      <template v-if="selected !== 'card'">
        <div v-show="!walletUnavailable" ref="walletRef" class="min-h-[48px]" data-testid="stripe-wallet-button"></div>
        <div
          v-if="walletUnavailable"
          class="rounded-[10px] border border-dashed border-gray-200 px-3 py-6 text-center text-sm text-gray-500 dark:border-dark-600 dark:text-gray-400"
          data-testid="stripe-wallet-unavailable"
        >
          <p>{{ t('openPay.walletUnavailable', { wallet: selectedMethod.name }) }}</p>
          <p class="mt-2 text-xs text-gray-400">{{ selected === 'apple_pay' ? t('openPay.applePayHint') : t('openPay.googlePayHint') }}</p>
        </div>
      </template>

      <!-- 银行卡：Stripe 卡表单 + 支付按钮 -->
      <template v-else>
        <div ref="cardRef" class="min-h-[180px]" data-testid="stripe-card-element"></div>
        <button
          class="h-12 w-full rounded-[10px] bg-[#1a1a1a] text-base font-semibold text-white transition-opacity disabled:cursor-not-allowed disabled:opacity-50 dark:bg-white dark:text-[#1a1a1a]"
          :disabled="submitting || !cardReady"
          data-testid="stripe-cashier-pay"
          @click="confirm"
        >
          <span v-if="submitting" class="flex items-center justify-center gap-2">
            <span class="h-4 w-4 animate-spin rounded-full border-2 border-current border-t-transparent"></span>
            {{ t('common.processing') }}
          </span>
          <span v-else>{{ payLabel }}</span>
        </button>
      </template>

      <p v-if="errorMessage" class="text-[13px] text-red-500" data-testid="stripe-cashier-error">{{ errorMessage }}</p>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Appearance, Stripe, StripeElements, StripeExpressCheckoutElement, StripePaymentElement } from '@stripe/stripe-js'

type MethodKey = 'apple_pay' | 'google_pay' | 'card'

const props = defineProps<{
  clientSecret: string
  publishableKey: string
  /** 卡表单支付按钮文案，如「支付 $10.00」 */
  payLabel: string
  /** 需要跳转验证（3DS 等）时 Stripe 回跳的地址 */
  returnUrl: string
  /** 站点允许的支付方式（站点管理里配置）；空 = 全部 */
  methods?: MethodKey[]
}>()

const emit = defineEmits<{
  (e: 'success'): void
}>()

const { t } = useI18n()

const ICON_APPLE = '<svg viewBox="0 0 24 24" class="h-6 w-6 fill-black dark:fill-white" aria-hidden="true"><path d="M16.37 12.62c-.02-2.2 1.8-3.26 1.88-3.31-1.03-1.5-2.62-1.7-3.18-1.73-1.35-.14-2.64.8-3.33.8-.69 0-1.74-.78-2.87-.76-1.47.02-2.83.86-3.6 2.18-1.53 2.66-.39 6.6 1.1 8.76.73 1.06 1.6 2.24 2.73 2.2 1.1-.04 1.51-.71 2.84-.71 1.32 0 1.7.71 2.86.69 1.18-.02 1.93-1.07 2.65-2.13.84-1.22 1.18-2.41 1.2-2.47-.03-.01-2.3-.88-2.32-3.5zM14.18 6.15c.6-.73 1.01-1.75.9-2.76-.87.04-1.92.58-2.54 1.31-.56.64-1.05 1.68-.92 2.67.97.08 1.96-.49 2.56-1.22z"/></svg>'
const ICON_GOOGLE = '<svg viewBox="0 0 24 24" class="h-6 w-6" aria-hidden="true"><path fill="#4285F4" d="M22.5 12.27c0-.79-.07-1.54-.2-2.27H12v4.3h5.9a5.04 5.04 0 0 1-2.2 3.3v2.74h3.56c2.08-1.92 3.24-4.74 3.24-8.07z"/><path fill="#34A853" d="M12 23c2.97 0 5.46-.98 7.28-2.66l-3.56-2.74c-.98.66-2.24 1.06-3.72 1.06-2.86 0-5.29-1.93-6.15-4.53H2.18v2.84A11 11 0 0 0 12 23z"/><path fill="#FBBC05" d="M5.85 14.13A6.6 6.6 0 0 1 5.5 12c0-.74.13-1.46.35-2.13V7.03H2.18A11 11 0 0 0 1 12c0 1.77.42 3.45 1.18 4.97l3.67-2.84z"/><path fill="#EA4335" d="M12 5.38c1.62 0 3.06.56 4.21 1.64l3.15-3.15C17.45 2.09 14.97 1 12 1A11 11 0 0 0 2.18 7.03l3.67 2.84C6.71 7.31 9.14 5.38 12 5.38z"/></svg>'
const ICON_CARD = '<svg viewBox="0 0 24 24" class="h-6 w-6 fill-[#1a1f71] dark:fill-white" aria-hidden="true"><path d="M3 5h18a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H3a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2zm-0 3v2h18V8H3zm0 5v4h18v-4H3zm2 1h5v2H5v-2z"/></svg>'

const methods = computed(() => {
  const all = [
    { key: 'apple_pay' as MethodKey, name: 'Apple Pay', hint: t('openPay.applePayDesc'), icon: ICON_APPLE },
    { key: 'google_pay' as MethodKey, name: 'Google Pay', hint: t('openPay.googlePayDesc'), icon: ICON_GOOGLE },
    { key: 'card' as MethodKey, name: t('openPay.card'), hint: t('openPay.cardDesc'), icon: ICON_CARD },
  ]
  const allowed = props.methods?.length ? all.filter((m) => props.methods!.includes(m.key)) : all
  return allowed.length ? allowed : all
})

/** 默认按设备选：iPhone / iPad / Mac 的 Safari 选 Apple Pay，安卓选 Google Pay，其余选银行卡；站点没开的方式跳过 */
function defaultMethod(): MethodKey {
  const allowed = methods.value.map((m) => m.key)
  let preferred: MethodKey = 'card'
  if (typeof navigator !== 'undefined') {
    const ua = navigator.userAgent
    const isSafari = /Safari/.test(ua) && !/Chrome|CriOS|Chromium|Edg|FxiOS|Firefox/.test(ua)
    if (/iPhone|iPad|iPod/.test(ua) || (/Macintosh/.test(ua) && isSafari)) preferred = 'apple_pay'
    else if (/Android/.test(ua)) preferred = 'google_pay'
  }
  if (allowed.includes(preferred)) return preferred
  return allowed.includes('card') ? 'card' : allowed[0]
}

const selected = ref<MethodKey>(defaultMethod())
const selectedMethod = computed(() => methods.value.find((m) => m.key === selected.value) || methods.value[0])
const walletRef = ref<HTMLElement | null>(null)
const cardRef = ref<HTMLElement | null>(null)
const initError = ref('')
const errorMessage = ref('')
const submitting = ref(false)
const cardReady = ref(false)
const walletUnavailable = ref(false)

let stripe: Stripe | null = null
let elements: StripeElements | null = null
let walletElement: StripeExpressCheckoutElement | null = null
let cardElement: StripePaymentElement | null = null
let disposed = false

// 与 checkout 收银台一致的输入框样式（暗色模式用 Stripe night 主题）
function cashierAppearance(): Appearance {
  if (document.documentElement.classList.contains('dark')) {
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

function destroyElements() {
  try {
    walletElement?.destroy()
    cardElement?.destroy()
  } catch {
    // ignore
  }
  walletElement = null
  cardElement = null
}

async function mountSelected(keepError = false) {
  if (disposed || !stripe || !elements) return
  destroyElements()
  if (!keepError) errorMessage.value = ''
  walletUnavailable.value = false
  cardReady.value = false
  await nextTick()

  if (selected.value === 'card') {
    if (!cardRef.value) return
    cardElement = elements.create('payment', {
      layout: 'tabs',
      wallets: { applePay: 'never', googlePay: 'never' },
    })
    cardElement.mount(cardRef.value)
    cardElement.on('ready', () => { cardReady.value = true })
    return
  }

  if (!walletRef.value) return
  const isApple = selected.value === 'apple_pay'
  walletElement = elements.create('expressCheckout', {
    // 只放选中的那个钱包；always = 平台支持就显示
    paymentMethods: {
      applePay: isApple ? 'always' : 'never',
      googlePay: isApple ? 'never' : 'always',
      link: 'never',
      paypal: 'never',
      amazonPay: 'never',
      klarna: 'never',
    },
    buttonType: { applePay: 'plain', googlePay: 'plain' },
    buttonHeight: 48,
  })
  walletElement.mount(walletRef.value)
  walletElement.on('ready', (event) => {
    const available = event?.availablePaymentMethods as Record<string, boolean> | undefined
    walletUnavailable.value = !available || !(isApple ? available.applePay : available.googlePay)
  })
  walletElement.on('confirm', () => { void confirm() })
}

// 站点方式配置变了（如晚到）且当前选中的不在里面时，换回默认
watch(methods, (list) => {
  if (!list.some((m) => m.key === selected.value)) {
    selected.value = defaultMethod()
    void mountSelected()
  }
})

function select(key: MethodKey) {
  if (selected.value === key || submitting.value) return
  selected.value = key
  void mountSelected()
}

async function confirm() {
  if (!stripe || !elements || submitting.value) return
  submitting.value = true
  errorMessage.value = ''
  let failed = false
  try {
    const { error } = await stripe.confirmPayment({
      elements,
      confirmParams: { return_url: props.returnUrl },
      redirect: 'if_required',
    })
    if (error) {
      failed = true
      errorMessage.value = error.message || t('openPay.payFailed')
    } else {
      emit('success')
    }
  } catch (err: unknown) {
    failed = true
    errorMessage.value = (err as { message?: string })?.message || t('openPay.payFailed')
  } finally {
    submitting.value = false
  }
  // 钱包付款失败后重新挂一个新的 Apple Pay / Google Pay 按钮，用户可以直接再点
  if (failed && selected.value !== 'card') {
    await mountSelected(true)
  }
}

onMounted(async () => {
  try {
    const { loadStripe } = await import('@stripe/stripe-js/pure')
    const instance = await loadStripe(props.publishableKey)
    if (disposed) return
    if (!instance) {
      initError.value = t('openPay.loadFailed')
      return
    }
    stripe = instance
    elements = instance.elements({ clientSecret: props.clientSecret, appearance: cashierAppearance() })
    await mountSelected()
  } catch (err: unknown) {
    initError.value = (err as { message?: string })?.message || t('openPay.loadFailed')
  }
})

onBeforeUnmount(() => {
  disposed = true
  destroyElements()
})

defineExpose({ select })
</script>
