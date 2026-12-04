<template>
  <!-- 开放 API 充值的支付链接：免登录收银台，按访问域名展示品牌，走该域名的 Stripe 账户 -->
  <div class="min-h-screen bg-[#f0f2f5] font-sans dark:bg-dark-950 sm:flex sm:items-center sm:justify-center sm:py-8" data-testid="open-pay">
    <div class="mx-auto flex min-h-screen w-full max-w-[500px] flex-col overflow-hidden bg-white shadow-[0_4px_12px_rgba(0,0,0,0.08)] dark:bg-dark-900 sm:min-h-0 sm:rounded-xl">
      <div class="flex items-center gap-2 px-5 pt-5" data-testid="open-pay-brand">
        <img v-if="appStore.siteLogo" :src="appStore.siteLogo" alt="" class="h-7 w-7 rounded object-contain" />
        <span class="truncate text-sm font-semibold text-gray-900 dark:text-white">{{ appStore.siteName }}</span>
      </div>

      <div v-if="phase === 'loading'" class="flex flex-1 items-center justify-center py-20">
        <div class="h-8 w-8 animate-spin rounded-full border-4 border-gray-900 border-t-transparent dark:border-white dark:border-t-transparent"></div>
      </div>

      <div v-else-if="phase === 'invalid'" class="flex flex-1 flex-col items-center px-5 py-12 text-center" data-testid="open-pay-invalid">
        <div class="mb-4 flex h-16 w-16 items-center justify-center rounded-full bg-red-100 dark:bg-red-900/30">
          <Icon name="exclamationCircle" size="xl" class="text-red-500" />
        </div>
        <p class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('openPay.invalid') }}</p>
        <p v-if="errorMessage" class="mt-2 text-sm text-gray-500 dark:text-gray-400">{{ errorMessage }}</p>
      </div>

      <template v-else>
        <div v-if="order" class="border-b border-gray-100 bg-gradient-to-br from-white to-[#f8faff] px-5 py-10 text-center dark:border-dark-700 dark:from-dark-900 dark:to-dark-800">
          <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('openPay.paymentAmount') }}</p>
          <p class="mt-2 text-4xl font-extrabold text-[#1a1a1a] dark:text-white" data-testid="open-pay-amount">{{ amountLabel }}</p>
          <p class="mt-2 text-xs text-gray-400 dark:text-gray-500">{{ t('openPay.orderId', { id: order.order_no }) }}</p>
        </div>

        <div class="flex flex-1 flex-col gap-4 p-5">
          <StripeCashierPanel
            v-if="phase === 'pay' && order?.client_secret && order?.publishable_key"
            :client-secret="order.client_secret"
            :publishable-key="order.publishable_key"
            :pay-label="t('openPay.payAmount', { amount: amountLabel })"
            :return-url="returnUrl"
            :methods="order.methods"
            @success="startConfirming"
          />

          <div v-else-if="phase === 'confirming'" class="flex flex-col items-center gap-3 py-8 text-center" data-testid="open-pay-confirming">
            <div class="h-10 w-10 animate-spin rounded-full border-4 border-gray-900 border-t-transparent dark:border-white dark:border-t-transparent"></div>
            <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('openPay.confirming') }}</p>
          </div>

          <div v-else-if="phase === 'success'" class="flex flex-col items-center gap-3 py-8 text-center" data-testid="open-pay-success">
            <div class="flex h-16 w-16 items-center justify-center rounded-full bg-green-100 dark:bg-green-900/30">
              <Icon name="check" size="lg" class="text-green-500" />
            </div>
            <p class="text-lg font-bold text-gray-900 dark:text-white">{{ t('openPay.success') }}</p>
            <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('openPay.successHint') }}</p>
          </div>

          <div v-else-if="phase === 'closed'" class="flex flex-col items-center gap-3 py-8 text-center" data-testid="open-pay-closed">
            <p class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('openPay.closed') }}</p>
            <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('openPay.closedHint') }}</p>
          </div>

          <div class="flex items-center gap-2 rounded-[10px] bg-[#f5f7fb] px-3 py-2.5 text-xs leading-snug text-[#5a6472] dark:bg-dark-800 dark:text-gray-400">
            <svg class="h-4 w-4 shrink-0 fill-[#6b7a99] dark:fill-gray-500" viewBox="0 0 24 24" aria-hidden="true">
              <path d="M12 2 4 5v6c0 5 3.4 9.4 8 11 4.6-1.6 8-6 8-11V5l-8-3Zm0 4.2a2.8 2.8 0 0 1 2.8 2.8v1.2h.4a1 1 0 0 1 1 1v4.6a1 1 0 0 1-1 1H8.8a1 1 0 0 1-1-1V11.2a1 1 0 0 1 1-1h.4V9A2.8 2.8 0 0 1 12 6.2Zm0 1.6A1.2 1.2 0 0 0 10.8 9v1.2h2.4V9A1.2 1.2 0 0 0 12 7.8Z" />
            </svg>
            {{ t('openPay.secureNote') }}
          </div>
        </div>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { useAppStore } from '@/stores/app'
import { getOpenPayOrder, type OpenPayOrder } from '@/api/openPay'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatPaymentAmount, normalizePaymentCurrency } from '@/components/payment/currency'
import StripeCashierPanel from '@/components/payment/StripeCashierPanel.vue'
import Icon from '@/components/icons/Icon.vue'

type Phase = 'loading' | 'invalid' | 'pay' | 'confirming' | 'success' | 'closed'

const POLL_INTERVAL_MS = 3000
const POLL_MAX_ATTEMPTS = 60

const i18n = useI18n()
const { t } = i18n
const route = useRoute()
const appStore = useAppStore()

const phase = ref<Phase>('loading')
const order = ref<OpenPayOrder | null>(null)
const errorMessage = ref('')
const token = computed(() => String(route.params.token || ''))
const returnUrl = computed(() => `${window.location.origin}/pay/${encodeURIComponent(token.value)}`)

let pollTimer: ReturnType<typeof setTimeout> | null = null
let pollAttempts = 0
let disposed = false

const amountLabel = computed(() => {
  if (!order.value) return ''
  const raw = i18n.locale as unknown
  const locale = typeof raw === 'string' ? raw : String((raw as { value?: string })?.value || '') || undefined
  return formatPaymentAmount(order.value.pay_amount, normalizePaymentCurrency(order.value.currency), locale)
})

function applyOrder(next: OpenPayOrder) {
  order.value = next
  if (next.status === 'COMPLETED') {
    phase.value = 'success'
  } else if (next.status === 'PAID') {
    // 已付款、余额到账中
    phase.value = 'confirming'
  } else if (next.status === 'PENDING') {
    // 付款后等 webhook 到账期间保持「确认中」
    if (phase.value !== 'confirming') phase.value = next.client_secret ? 'pay' : 'closed'
  } else {
    phase.value = 'closed'
  }
}

async function load(): Promise<void> {
  try {
    applyOrder(await getOpenPayOrder(token.value))
  } catch (err: unknown) {
    if (phase.value === 'confirming') return
    errorMessage.value = extractI18nErrorMessage(err, t, 'openPay.errors', '')
    phase.value = 'invalid'
  }
}

function startConfirming() {
  phase.value = 'confirming'
  pollAttempts = 0
  schedulePoll()
}

function schedulePoll() {
  if (disposed) return
  pollTimer = setTimeout(async () => {
    pollAttempts++
    await load()
    if (disposed || phase.value !== 'confirming') return
    if (pollAttempts < POLL_MAX_ATTEMPTS) schedulePoll()
  }, POLL_INTERVAL_MS)
}

onMounted(async () => {
  if (!token.value) {
    phase.value = 'invalid'
    return
  }
  // Stripe 跳转验证（3DS 等）回来时带 redirect_status：先进入确认中，等到账
  const redirectStatus = String(route.query.redirect_status || '')
  if (redirectStatus === 'succeeded' || redirectStatus === 'processing') {
    phase.value = 'confirming'
  }
  await load()
  if (phase.value === 'confirming') schedulePoll()
})

onUnmounted(() => {
  disposed = true
  if (pollTimer) clearTimeout(pollTimer)
})
</script>
