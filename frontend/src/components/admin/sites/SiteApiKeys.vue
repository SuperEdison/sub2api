<template>
  <!-- 站点的开放 API 密钥：密钥绑定本站点域名 -->
  <div class="space-y-4" data-testid="site-api-keys">
    <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.sites.api.description') }}</p>

    <div
      v-if="revealed"
      class="space-y-2 rounded-lg border border-amber-300 bg-amber-50 p-4 dark:border-amber-700 dark:bg-amber-900/20"
      data-testid="site-api-key-secret"
    >
      <p class="text-sm font-semibold text-amber-800 dark:text-amber-300">{{ t('admin.sites.api.secretTitle') }}</p>
      <div class="flex items-center gap-2">
        <code class="min-w-0 flex-1 break-all rounded bg-white px-2 py-1.5 font-mono text-xs text-gray-900 dark:bg-dark-800 dark:text-gray-100">{{ revealed }}</code>
        <button type="button" class="btn btn-secondary btn-sm" @click="copySecret">
          {{ copied ? t('admin.sites.api.copied') : t('admin.sites.api.copy') }}
        </button>
      </div>
      <p class="text-xs text-amber-700 dark:text-amber-400">{{ t('admin.sites.api.secretHint', { domain: primaryDomain(domains) }) }}</p>
      <button type="button" class="btn btn-primary btn-sm" @click="revealed = ''">{{ t('admin.sites.api.done') }}</button>
    </div>

    <p v-if="loading" class="text-sm text-gray-500">{{ t('common.loading') }}</p>
    <template v-else>
      <p v-if="keys.length === 0" class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.sites.api.empty') }}</p>

      <div
        v-for="key in keys"
        :key="key.id"
        class="space-y-2 rounded-lg border border-gray-200 p-3 dark:border-dark-600"
        data-testid="site-api-key"
      >
        <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-gray-500 dark:text-gray-400">
          <span class="font-mono">{{ key.key_prefix }}…</span>
          <span>{{ t('admin.sites.api.createdAt', { time: formatTime(key.created_at) }) }}</span>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <input v-model="key.name" type="text" class="input min-w-0 flex-1" :placeholder="t('admin.sites.api.namePlaceholder')" />
          <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
            <input v-model="key.enabled" type="checkbox" class="h-4 w-4" />
            {{ t('admin.sites.api.enabled') }}
          </label>
          <button type="button" class="btn btn-primary btn-sm" :disabled="busy" @click="save(key)">{{ t('admin.sites.api.save') }}</button>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="pending = { kind: 'reset', key }">{{ t('admin.sites.api.reset') }}</button>
          <button type="button" class="btn btn-secondary btn-sm text-red-600" :disabled="busy" @click="pending = { kind: 'delete', key }">{{ t('admin.sites.api.delete') }}</button>
        </div>
        <div>
          <label class="input-label">{{ t('admin.sites.api.ipWhitelist') }}</label>
          <textarea v-model="key.ip_whitelist" rows="2" class="input font-mono text-xs" :placeholder="t('admin.sites.api.ipWhitelistPlaceholder')" data-testid="site-api-key-ips"></textarea>
          <p class="mt-1 text-xs" :class="key.ip_whitelist.trim() ? 'text-gray-500 dark:text-gray-400' : 'text-amber-600'">
            {{ key.ip_whitelist.trim() ? t('admin.sites.api.ipWhitelistHint') : t('admin.sites.api.ipWhitelistEmpty') }}
          </p>
        </div>
        <div>
          <label class="input-label">{{ t('admin.sites.api.notifyUrl') }}</label>
          <input v-model="key.notify_url" type="text" class="input font-mono text-xs" :placeholder="t('admin.sites.api.notifyUrlPlaceholder')" data-testid="site-api-key-notify" />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.sites.api.notifyUrlHint') }}</p>
        </div>
        <div v-if="key.notify_secret" class="flex flex-wrap items-center gap-2 text-xs text-gray-600 dark:text-gray-300">
          <span>{{ t('admin.sites.api.notifySecret') }}:</span>
          <code class="font-mono">{{ shownSecrets[key.id] ? key.notify_secret : `${key.notify_secret.slice(0, 15)}…` }}</code>
          <button type="button" class="text-primary-600 hover:underline" @click="shownSecrets[key.id] = !shownSecrets[key.id]">
            {{ shownSecrets[key.id] ? t('admin.sites.api.hide') : t('admin.sites.api.show') }}
          </button>
          <button type="button" class="text-primary-600 hover:underline" @click="copyText(key.notify_secret)">{{ t('admin.sites.api.copy') }}</button>
        </div>
      </div>

      <div class="space-y-2 rounded-lg border border-dashed border-gray-300 p-3 dark:border-dark-500">
        <input v-model="draftName" type="text" class="input" :placeholder="t('admin.sites.api.namePlaceholder')" data-testid="site-api-key-name" />
        <textarea v-model="draftIps" rows="2" class="input font-mono text-xs" :placeholder="t('admin.sites.api.ipWhitelistPlaceholder')" data-testid="site-api-key-new-ips"></textarea>
        <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.sites.api.ipWhitelistHint') }}</p>
        <input v-model="draftNotifyUrl" type="text" class="input font-mono text-xs" :placeholder="t('admin.sites.api.notifyUrlPlaceholder')" data-testid="site-api-key-new-notify" />
        <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.sites.api.notifyUrlHint') }}</p>
        <button type="button" class="btn btn-secondary" :disabled="busy" data-testid="site-api-key-create" @click="create">{{ t('admin.sites.api.create') }}</button>
      </div>
    </template>

    <ConfirmDialog
      :show="!!pending"
      :title="pending?.kind === 'delete' ? t('admin.sites.api.confirmDeleteTitle') : t('admin.sites.api.confirmResetTitle')"
      :message="pending ? t(pending.kind === 'delete' ? 'admin.sites.api.confirmDelete' : 'admin.sites.api.confirmReset', { name: pending.key.name || pending.key.key_prefix }) : ''"
      danger
      @confirm="runPending"
      @cancel="pending = null"
    />
    <TotpStepUpDialog :controller="stepUp" />
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import {
  createOpenApiKey,
  deleteOpenApiKey,
  listOpenApiKeys,
  resetOpenApiKey,
  updateOpenApiKey,
  type OpenApiKey,
} from '@/api/admin/openApiKeys'
import { useAppStore } from '@/stores'
import { useStepUp, isStepUpBlocked, isStepUpCancelled, stepUpBlockReason } from '@/composables/useStepUp'
import { extractApiErrorMessage } from '@/utils/apiError'
import { domainsOverlap, parseDomains, primaryDomain } from './siteDomains'

const props = defineProps<{
  /** 站点已保存的域名（逗号分隔） */
  domains: string
}>()

const emit = defineEmits<{
  (e: 'changed', count: number): void
}>()

const { t } = useI18n()
const appStore = useAppStore()
const stepUp = useStepUp()

const keys = ref<OpenApiKey[]>([])
const loading = ref(true)
const busy = ref(false)
const draftName = ref('')
const draftIps = ref('')
const draftNotifyUrl = ref('')
const shownSecrets = reactive<Record<string, boolean>>({})

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    appStore.showSuccess(t('admin.sites.api.copied'))
  } catch {
    // clipboard unavailable
  }
}
const revealed = ref('')
const copied = ref(false)
const pending = ref<{ kind: 'reset' | 'delete'; key: OpenApiKey } | null>(null)

function formatTime(unix: number): string {
  return unix ? new Date(unix * 1000).toLocaleString() : '-'
}

function reveal(secret: string) {
  revealed.value = secret
  copied.value = false
}

async function copySecret() {
  try {
    await navigator.clipboard.writeText(revealed.value)
    copied.value = true
  } catch {
    copied.value = false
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
    keys.value = (await listOpenApiKeys()).filter((k) => domainsOverlap(k.domains, props.domains))
    emit('changed', keys.value.length)
  } catch (error) {
    showError(error)
  } finally {
    loading.value = false
  }
}

async function create() {
  busy.value = true
  try {
    const res = await stepUp.run(() => createOpenApiKey(draftName.value.trim(), parseDomains(props.domains).join(','), draftIps.value, draftNotifyUrl.value.trim()))
    keys.value.push(res.key)
    reveal(res.secret)
    draftName.value = ''
    draftIps.value = ''
    draftNotifyUrl.value = ''
    emit('changed', keys.value.length)
  } catch (error) {
    showError(error)
  } finally {
    busy.value = false
  }
}

async function save(key: OpenApiKey) {
  busy.value = true
  try {
    Object.assign(key, await updateOpenApiKey(key.id, { name: key.name, domains: key.domains, ip_whitelist: key.ip_whitelist, notify_url: key.notify_url.trim(), enabled: key.enabled }))
    appStore.showSuccess(t('admin.sites.api.saved'))
  } catch (error) {
    showError(error)
  } finally {
    busy.value = false
  }
}

async function runPending() {
  const action = pending.value
  pending.value = null
  if (!action) return
  busy.value = true
  try {
    if (action.kind === 'reset') {
      const res = await stepUp.run(() => resetOpenApiKey(action.key.id))
      Object.assign(action.key, res.key)
      reveal(res.secret)
    } else {
      await stepUp.run(() => deleteOpenApiKey(action.key.id))
      keys.value = keys.value.filter((k) => k.id !== action.key.id)
      emit('changed', keys.value.length)
      appStore.showSuccess(t('admin.sites.api.deleted'))
    }
  } catch (error) {
    showError(error)
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>
