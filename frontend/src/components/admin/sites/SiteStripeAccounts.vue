<template>
  <!-- 站点的 Stripe 收款账户（开放站点充值专用，与原有支付渠道互不影响） -->
  <div class="space-y-4" data-testid="site-stripe-accounts">
    <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.sites.stripe.description') }}</p>

    <p v-if="loading" class="text-sm text-gray-500">{{ t('common.loading') }}</p>
    <template v-else>
      <p v-if="accounts.length === 0 && !form" class="text-sm text-amber-600 dark:text-amber-400" data-testid="site-stripe-empty">{{ t('admin.sites.stripe.empty') }}</p>

      <div
        v-for="acc in accounts"
        :key="acc.id"
        class="space-y-2 rounded-lg border border-gray-200 px-4 py-3 dark:border-dark-600"
        data-testid="site-stripe-account"
      >
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="min-w-0">
            <p class="font-medium text-gray-900 dark:text-white">{{ acc.name || acc.id }}</p>
            <p class="text-xs text-gray-500 dark:text-gray-400">
              <span class="font-mono">{{ acc.secret_key_hint || '-' }}</span>
              · {{ acc.currency }} · {{ t('admin.sites.stripe.creditRateShort', { rate: acc.credit_rate }) }}
              <template v-if="acc.egress_proxy"> · {{ acc.egress_proxy }}</template>
            </p>
            <p v-if="otherDomains(acc).length" class="text-xs text-gray-400">{{ t('admin.sites.stripe.otherDomains', { domains: otherDomains(acc).join(', ') }) }}</p>
          </div>
          <div class="flex items-center gap-3">
            <span class="text-xs" :class="acc.enabled ? 'text-green-600' : 'text-gray-400'">
              {{ acc.enabled ? t('admin.sites.stripe.statusEnabled') : t('admin.sites.stripe.statusDisabled') }}
            </span>
            <button type="button" class="btn btn-secondary btn-sm" data-testid="site-stripe-edit" @click="openEdit(acc)">{{ t('admin.sites.stripe.edit') }}</button>
            <button type="button" class="btn btn-secondary btn-sm text-red-600" @click="deleting = acc">{{ t('admin.sites.stripe.delete') }}</button>
          </div>
        </div>
        <!-- 这个账户在 Stripe 后台要配的 webhook -->
        <div class="space-y-1 rounded bg-gray-50 p-2 text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300">
          <p class="flex flex-wrap items-center gap-2">
            <span>{{ t('admin.sites.stripe.webhookUrl') }}:</span>
            <code class="break-all font-mono" data-testid="site-stripe-webhook-url">{{ webhookUrl() }}</code>
            <button type="button" class="text-primary-600 hover:underline" @click="copy(webhookUrl())">{{ copied === webhookUrl() ? t('admin.sites.stripe.copied') : t('admin.sites.stripe.copy') }}</button>
          </p>
          <p>{{ t('admin.sites.stripe.webhookEvents') }}: <code class="font-mono">{{ WEBHOOK_EVENTS.join(', ') }}</code></p>
          <p v-if="!acc.webhook_secret_set" class="text-amber-600">{{ t('admin.sites.stripe.webhookSecretMissing') }}</p>
        </div>
      </div>

      <div v-if="form" class="space-y-3 rounded-lg border border-primary-200 p-4 dark:border-primary-800" data-testid="site-stripe-form">
        <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
          <div>
            <label class="input-label">{{ t('admin.sites.stripe.name') }}</label>
            <input v-model="form.name" type="text" class="input" :placeholder="t('admin.sites.stripe.namePlaceholder')" data-testid="site-stripe-name" />
          </div>
          <div>
            <label class="input-label">{{ t('admin.sites.stripe.currency') }}</label>
            <select v-model="form.currency" class="input">
              <option v-for="c in CURRENCIES" :key="c" :value="c">{{ c }}</option>
            </select>
          </div>
          <div class="md:col-span-2">
            <label class="input-label">{{ t('admin.sites.stripe.publishableKey') }}</label>
            <input v-model="form.publishable_key" type="text" class="input font-mono text-sm" autocomplete="off" data-testid="site-stripe-pk" />
          </div>
          <div class="md:col-span-2">
            <label class="input-label">{{ t('admin.sites.stripe.secretKey') }}</label>
            <input
              v-model="form.secret_key"
              type="password"
              class="input font-mono text-sm"
              autocomplete="new-password"
              :placeholder="editingId ? t('admin.sites.stripe.secretKeep') : ''"
              data-testid="site-stripe-sk"
            />
          </div>
          <div class="md:col-span-2">
            <label class="input-label">{{ t('admin.sites.stripe.webhookSecret') }}</label>
            <input
              v-model="form.webhook_secret"
              type="password"
              class="input font-mono text-sm"
              autocomplete="new-password"
              :placeholder="editingId ? t('admin.sites.stripe.secretKeep') : ''"
              data-testid="site-stripe-whsec"
            />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.sites.stripe.webhookSecretHint') }}</p>
          </div>
          <div>
            <label class="input-label">{{ t('admin.sites.stripe.creditRate') }}</label>
            <input v-model.number="form.credit_rate" type="number" min="0" step="0.0001" class="input" data-testid="site-stripe-rate" />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.sites.stripe.creditRateHint', { currency: form.currency }) }}</p>
          </div>
          <div>
            <label class="input-label">{{ t('admin.sites.stripe.egressProxy') }}</label>
            <input v-model="form.egress_proxy" type="text" class="input font-mono text-sm" placeholder="http://10.0.5.12:3128" />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.sites.stripe.egressProxyHint') }}</p>
          </div>
        </div>
        <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
          <input v-model="form.enabled" type="checkbox" class="h-4 w-4" />
          {{ t('admin.sites.stripe.enabled') }}
        </label>
        <div class="flex gap-2">
          <button type="button" class="btn btn-primary btn-sm" :disabled="saving" data-testid="site-stripe-save" @click="save">{{ t('admin.sites.stripe.save') }}</button>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="saving" @click="form = null">{{ t('admin.sites.stripe.cancel') }}</button>
        </div>
      </div>

      <button v-if="!form" type="button" class="btn btn-secondary" data-testid="site-stripe-add" @click="openCreate">{{ t('admin.sites.stripe.add') }}</button>
    </template>

    <ConfirmDialog
      :show="!!deleting"
      :title="t('admin.sites.stripe.delete')"
      :message="deleting ? t('admin.sites.stripe.confirmDelete', { name: deleting.name || deleting.id }) : ''"
      danger
      @confirm="remove"
      @cancel="deleting = null"
    />
    <TotpStepUpDialog :controller="stepUp" />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import {
  createOpenSiteAccount,
  deleteOpenSiteAccount,
  listOpenSiteAccounts,
  updateOpenSiteAccount,
  type OpenSiteAccount,
  type OpenSiteAccountInput,
} from '@/api/admin/openSiteAccounts'
import { useAppStore } from '@/stores'
import { useStepUp, isStepUpBlocked, isStepUpCancelled, stepUpBlockReason } from '@/composables/useStepUp'
import { extractApiErrorMessage } from '@/utils/apiError'
import { domainsOverlap, parseDomains, primaryDomain } from './siteDomains'

const CURRENCIES = ['USD', 'EUR', 'GBP', 'HKD', 'SGD', 'AUD', 'CAD', 'JPY', 'CNY']
// 付款成功 / 付款失败（记录原因）/ 退款 / 拒付
const WEBHOOK_EVENTS = [
  'payment_intent.succeeded',
  'payment_intent.payment_failed',
  'charge.refunded',
  'charge.dispute.created',
  'charge.dispute.updated',
  'charge.dispute.closed',
]

const props = defineProps<{
  /** 站点已保存的域名（逗号分隔） */
  domains: string
}>()

const emit = defineEmits<{
  (e: 'changed', accounts: OpenSiteAccount[]): void
}>()

const { t } = useI18n()
const appStore = useAppStore()
const stepUp = useStepUp()

const all = ref<OpenSiteAccount[]>([])
const loading = ref(true)
const saving = ref(false)
const form = ref<OpenSiteAccountInput | null>(null)
const editingId = ref<string | null>(null)
const deleting = ref<OpenSiteAccount | null>(null)
const copied = ref('')

const accounts = computed(() => all.value.filter((a) => domainsOverlap(a.domains, props.domains)))

// 和官方支付共用同一个 Stripe webhook 地址（后端按订单分给开放充值或官方支付）
function webhookUrl(): string {
  return `https://${primaryDomain(props.domains) || 'your-domain.com'}/api/v1/payment/webhook/stripe`
}

function otherDomains(acc: OpenSiteAccount): string[] {
  const mine = parseDomains(props.domains)
  return parseDomains(acc.domains).filter((d) => !mine.includes(d))
}

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = text
  } catch {
    copied.value = ''
  }
}

function showError(error: unknown) {
  if (isStepUpCancelled(error)) return
  if (isStepUpBlocked(error)) {
    appStore.showError(stepUpBlockReason(error) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? t('stepUp.adminApiKeyForbidden') : t('stepUp.notEnabled'))
    return
  }
  appStore.showError(extractApiErrorMessage(error, t('common.error')))
}

async function load() {
  loading.value = true
  try {
    all.value = await listOpenSiteAccounts()
    emit('changed', accounts.value)
  } catch (error) {
    showError(error)
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editingId.value = null
  form.value = {
    name: '',
    domains: parseDomains(props.domains).join(','),
    publishable_key: '',
    secret_key: '',
    webhook_secret: '',
    currency: 'USD',
    credit_rate: 1,
    egress_proxy: '',
    enabled: true,
  }
}

function openEdit(acc: OpenSiteAccount) {
  editingId.value = acc.id
  form.value = {
    name: acc.name,
    // 编辑不改绑定域名（账户可能同时绑了别的站点）
    domains: acc.domains,
    publishable_key: acc.publishable_key,
    secret_key: '',
    webhook_secret: '',
    currency: acc.currency,
    credit_rate: acc.credit_rate,
    egress_proxy: acc.egress_proxy,
    enabled: acc.enabled,
  }
}

async function save() {
  const f = form.value
  if (!f) return
  saving.value = true
  try {
    const input: OpenSiteAccountInput = {
      ...f,
      name: f.name.trim(),
      publishable_key: f.publishable_key.trim(),
      secret_key: f.secret_key.trim(),
      webhook_secret: f.webhook_secret.trim(),
      egress_proxy: f.egress_proxy.trim(),
    }
    const id = editingId.value
    await stepUp.run(() => (id ? updateOpenSiteAccount(id, input) : createOpenSiteAccount(input)))
    form.value = null
    appStore.showSuccess(t('admin.sites.stripe.saved'))
    await load()
  } catch (error) {
    showError(error)
  } finally {
    saving.value = false
  }
}

async function remove() {
  const acc = deleting.value
  deleting.value = null
  if (!acc) return
  try {
    await stepUp.run(() => deleteOpenSiteAccount(acc.id))
    await load()
  } catch (error) {
    showError(error)
  }
}

onMounted(load)
</script>
