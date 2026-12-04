<template>
  <AppLayout>
    <div class="space-y-6" data-testid="sites-view">
      <section class="flex flex-col gap-4 border-b border-gray-200 pb-5 dark:border-dark-700 sm:flex-row sm:items-end sm:justify-between">
        <div class="min-w-0">
          <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('admin.sites.title') }}</h2>
          <p class="mt-1 max-w-3xl text-sm text-gray-500 dark:text-gray-400">{{ t('admin.sites.description') }}</p>
        </div>
        <button type="button" class="btn btn-primary" data-testid="sites-add" @click="openCreate">{{ t('admin.sites.add') }}</button>
      </section>

      <p v-if="loading" class="text-sm text-gray-500 dark:text-gray-400">{{ t('common.loading') }}</p>
      <p v-else-if="loadError" class="text-sm text-red-600 dark:text-red-400">
        {{ t('admin.sites.loadFailed') }}
        <button type="button" class="ml-2 underline" @click="load">{{ t('admin.sites.retry') }}</button>
      </p>
      <template v-else>
        <div v-if="sites.length === 0" class="card p-6 text-sm text-gray-500 dark:text-gray-400" data-testid="sites-empty">{{ t('admin.sites.empty') }}</div>

        <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <div v-for="(site, index) in sites" :key="site.domains + index" class="card flex flex-col gap-3 p-5" data-testid="site-card">
            <div class="flex items-center gap-3">
              <img v-if="site.site_logo" :src="site.site_logo" alt="" class="h-10 w-10 rounded object-contain" />
              <div v-else class="flex h-10 w-10 items-center justify-center rounded bg-gray-100 text-lg font-bold text-gray-500 dark:bg-dark-700">
                {{ (site.site_name || '?').slice(0, 1).toUpperCase() }}
              </div>
              <div class="min-w-0 flex-1">
                <p class="truncate font-semibold text-gray-900 dark:text-white">{{ site.site_name || t('admin.sites.untitled') }}</p>
                <p class="truncate font-mono text-xs text-gray-500 dark:text-gray-400">{{ site.domains }}</p>
              </div>
            </div>
            <div class="flex flex-wrap gap-2 text-xs">
              <span
                class="rounded px-2 py-1"
                :class="stripeCount(site) ? 'bg-green-50 text-green-700 dark:bg-green-900/20 dark:text-green-400' : 'bg-amber-50 text-amber-700 dark:bg-amber-900/20 dark:text-amber-400'"
              >
                {{ stripeCount(site) ? t('admin.sites.stripeCount', { n: stripeCount(site) }) : t('admin.sites.noStripe') }}
              </span>
              <span class="rounded bg-gray-100 px-2 py-1 text-gray-600 dark:bg-dark-700 dark:text-gray-300">{{ t('admin.sites.apiKeyCount', { n: apiKeyCount(site) }) }}</span>
              <span class="rounded bg-gray-100 px-2 py-1 text-gray-600 dark:bg-dark-700 dark:text-gray-300">{{ methodSummary(site) }}</span>
            </div>
            <div class="flex gap-2">
              <button type="button" class="btn btn-secondary btn-sm" data-testid="site-edit" @click="openEdit(index)">{{ t('admin.sites.edit') }}</button>
              <button type="button" class="btn btn-secondary btn-sm text-red-600" @click="deletingIndex = index">{{ t('admin.sites.delete') }}</button>
            </div>
          </div>
        </div>

        <p class="text-xs text-gray-400 dark:text-gray-500">{{ t('admin.sites.infraHint') }}</p>
      </template>
    </div>

    <BaseDialog :show="dialogOpen" :title="editingIndex === null ? t('admin.sites.dialogCreate') : t('admin.sites.dialogEdit')" width="wide" @close="closeDialog">
      <div class="space-y-5" data-testid="site-editor">
        <div class="flex gap-1 border-b border-gray-200 dark:border-dark-700">
          <button
            v-for="tab in tabs"
            :key="tab"
            type="button"
            class="-mb-px border-b-2 px-3 py-2 text-sm"
            :class="activeTab === tab ? 'border-primary-600 font-medium text-primary-600' : 'border-transparent text-gray-500 hover:text-gray-700 dark:text-gray-400'"
            :data-testid="`site-tab-${tab}`"
            @click="activeTab = tab"
          >
            {{ t(`admin.sites.tabs.${tab}`) }}
          </button>
        </div>

        <!-- 基本信息 -->
        <div v-show="activeTab === 'basic'" class="space-y-4">
          <div>
            <label class="input-label">{{ t('admin.sites.fields.domains') }} <span class="text-red-500">*</span></label>
            <input v-model="draft.domains" type="text" class="input font-mono text-sm" :placeholder="t('admin.sites.fields.domainsPlaceholder')" data-testid="site-domains" />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.sites.fields.domainsHint') }}</p>
          </div>
          <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
            <div v-for="field in textFields" :key="field.key">
              <label class="input-label">{{ t(`admin.sites.fields.${field.label}`) }}</label>
              <input v-model="draft[field.key]" type="text" class="input" :placeholder="t('admin.sites.fields.inheritPlaceholder')" :data-testid="`site-field-${field.key}`" />
              <p v-if="field.hint" class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t(`admin.sites.fields.${field.hint}`) }}</p>
            </div>
          </div>
          <div>
            <label class="input-label">{{ t('admin.sites.fields.siteLogo') }}</label>
            <ImageUpload
              v-model="draft.site_logo"
              mode="image"
              :upload-label="t('admin.settings.site.uploadImage')"
              :remove-label="t('admin.settings.site.remove')"
              :hint="t('admin.settings.site.logoHint')"
              :max-size="300 * 1024"
            />
          </div>
          <div>
            <label class="input-label">{{ t('admin.sites.fields.homeContent') }}</label>
            <textarea v-model="draft.home_content" rows="4" class="input font-mono text-sm" :placeholder="t('admin.sites.fields.inheritPlaceholder')"></textarea>
          </div>
        </div>

        <!-- 收银台 -->
        <div v-show="activeTab === 'cashier'" class="space-y-4">
          <div>
            <label class="input-label">{{ t('admin.sites.cashier.methods') }}</label>
            <div class="flex flex-wrap gap-4">
              <label v-for="m in CASHIER_METHODS" :key="m.key" class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
                <input v-model="draftMethods" type="checkbox" :value="m.key" class="h-4 w-4" :data-testid="`site-method-${m.key}`" />
                {{ t(`admin.sites.cashier.${m.label}`) }}
              </label>
            </div>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.sites.cashier.methodsHint') }}</p>
          </div>
          <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
            <div>
              <label class="input-label">{{ t('admin.sites.cashier.productNamePrefix') }}</label>
              <input v-model="draft.product_name_prefix" type="text" class="input" :placeholder="draft.site_name || t('admin.sites.fields.inheritPlaceholder')" />
            </div>
            <div>
              <label class="input-label">{{ t('admin.sites.cashier.productNameSuffix') }}</label>
              <input v-model="draft.product_name_suffix" type="text" class="input" />
            </div>
          </div>
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.sites.cashier.productNameHint') }}</p>
        </div>

        <!-- 收款账户 / 开放 API：站点保存后才能配置（按已保存的域名归属） -->
        <template v-if="activeTab === 'stripe' || activeTab === 'api'">
          <p v-if="!savedDomains" class="rounded-lg bg-gray-50 p-4 text-sm text-gray-600 dark:bg-dark-800 dark:text-gray-300" data-testid="site-save-first">
            {{ t('admin.sites.saveFirst') }}
          </p>
          <SiteStripeAccounts v-else-if="activeTab === 'stripe'" :key="`stripe-${savedDomains}`" :domains="savedDomains" @changed="loadAccounts" />
          <SiteApiKeys v-else :key="`api-${savedDomains}`" :domains="savedDomains" @changed="loadApiKeys" />
        </template>
      </div>

      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" @click="closeDialog">{{ t('common.cancel') }}</button>
          <button
            v-if="activeTab === 'basic' || activeTab === 'cashier'"
            type="button"
            class="btn btn-primary"
            :disabled="saving || !draft.domains.trim()"
            data-testid="site-save"
            @click="saveSite"
          >
            {{ t('admin.sites.save') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <ConfirmDialog
      :show="deletingIndex !== null"
      :title="t('admin.sites.confirmDeleteTitle')"
      :message="deletingIndex !== null ? t('admin.sites.confirmDelete', { name: sites[deletingIndex]?.site_name || sites[deletingIndex]?.domains || '' }) : ''"
      danger
      @confirm="deleteSite"
      @cancel="deletingIndex = null"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ImageUpload from '@/components/common/ImageUpload.vue'
import SiteStripeAccounts from '@/components/admin/sites/SiteStripeAccounts.vue'
import SiteApiKeys from '@/components/admin/sites/SiteApiKeys.vue'
import { domainsOverlap } from '@/components/admin/sites/siteDomains'
import { getSiteDomainBrands, updateSiteDomainBrands, type SiteDomainBrand } from '@/api/admin/domainBrands'
import { listOpenApiKeys, type OpenApiKey } from '@/api/admin/openApiKeys'
import { listOpenSiteAccounts, type OpenSiteAccount } from '@/api/admin/openSiteAccounts'
import { useAppStore } from '@/stores'
import { extractApiErrorMessage } from '@/utils/apiError'

type Tab = 'basic' | 'cashier' | 'stripe' | 'api'
type TextKey = 'site_name' | 'site_subtitle' | 'contact_info' | 'doc_url' | 'frontend_url'
type SiteForm = Required<SiteDomainBrand>

const CASHIER_METHODS = [
  { key: 'apple_pay', label: 'applePay' },
  { key: 'google_pay', label: 'googlePay' },
  { key: 'card', label: 'card' },
] as const
const ALL_METHOD_KEYS: string[] = CASHIER_METHODS.map((m) => m.key)

const { t } = useI18n()
const appStore = useAppStore()

const tabs: Tab[] = ['basic', 'cashier', 'stripe', 'api']
const textFields: { key: TextKey; label: string; hint?: string }[] = [
  { key: 'site_name', label: 'siteName' },
  { key: 'site_subtitle', label: 'siteSubtitle' },
  { key: 'contact_info', label: 'contactInfo' },
  { key: 'doc_url', label: 'docUrl' },
  { key: 'frontend_url', label: 'frontendUrl', hint: 'frontendUrlHint' },
]

const sites = ref<SiteForm[]>([])
const accounts = ref<OpenSiteAccount[]>([])
const apiKeys = ref<OpenApiKey[]>([])
const loading = ref(true)
const loadError = ref(false)
const saving = ref(false)

const dialogOpen = ref(false)
const editingIndex = ref<number | null>(null)
const activeTab = ref<Tab>('basic')
const draft = ref<SiteForm>(toForm())
const draftMethods = ref<string[]>([...ALL_METHOD_KEYS])
const deletingIndex = ref<number | null>(null)

/** 已保存站点的域名：收款账户和 API 密钥按它归属 */
const savedDomains = computed(() => (editingIndex.value === null ? '' : sites.value[editingIndex.value]?.domains || ''))

function toForm(brand: Partial<SiteDomainBrand> = {}): SiteForm {
  return {
    domains: brand.domains || '',
    site_name: brand.site_name || '',
    site_logo: brand.site_logo || '',
    site_subtitle: brand.site_subtitle || '',
    contact_info: brand.contact_info || '',
    doc_url: brand.doc_url || '',
    home_content: brand.home_content || '',
    frontend_url: brand.frontend_url || '',
    product_name_prefix: brand.product_name_prefix || '',
    product_name_suffix: brand.product_name_suffix || '',
    cashier_methods: brand.cashier_methods || '',
  }
}

function methodsOf(site: SiteForm): string[] {
  const list = site.cashier_methods.split(',').map((m) => m.trim()).filter(Boolean)
  return list.length ? list : [...ALL_METHOD_KEYS]
}

function methodSummary(site: SiteForm): string {
  const labels: Record<string, string> = { apple_pay: 'applePay', google_pay: 'googlePay', card: 'card' }
  return methodsOf(site).map((m) => t(`admin.sites.cashier.${labels[m]}`)).join(' / ')
}

function stripeCount(site: SiteForm): number {
  return accounts.value.filter((a) => a.enabled && domainsOverlap(a.domains, site.domains)).length
}

function apiKeyCount(site: SiteForm): number {
  return apiKeys.value.filter((k) => domainsOverlap(k.domains, site.domains)).length
}

async function loadAccounts() {
  try {
    accounts.value = await listOpenSiteAccounts()
  } catch {
    // 统计数字拿不到不影响编辑
  }
}

async function loadApiKeys() {
  try {
    apiKeys.value = await listOpenApiKeys()
  } catch {
    // 同上
  }
}

async function load() {
  loading.value = true
  loadError.value = false
  try {
    sites.value = (await getSiteDomainBrands()).map(toForm)
  } catch {
    loadError.value = true
  } finally {
    loading.value = false
  }
  await Promise.all([loadAccounts(), loadApiKeys()])
}

function openCreate() {
  editingIndex.value = null
  draft.value = toForm()
  draftMethods.value = [...ALL_METHOD_KEYS]
  activeTab.value = 'basic'
  dialogOpen.value = true
}

function openEdit(index: number) {
  editingIndex.value = index
  draft.value = toForm(sites.value[index])
  draftMethods.value = methodsOf(sites.value[index])
  activeTab.value = 'basic'
  dialogOpen.value = true
}

function closeDialog() {
  dialogOpen.value = false
}

async function persist(list: SiteForm[]): Promise<boolean> {
  saving.value = true
  try {
    sites.value = (await updateSiteDomainBrands(list)).map(toForm)
    return true
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
    return false
  } finally {
    saving.value = false
  }
}

async function saveSite() {
  if (draftMethods.value.length === 0) {
    appStore.showError(t('admin.sites.cashier.atLeastOne'))
    activeTab.value = 'cashier'
    return
  }
  const site: SiteForm = {
    ...draft.value,
    // 全选 = 不限制（以后新增方式也自动出现）
    cashier_methods: draftMethods.value.length === ALL_METHOD_KEYS.length ? '' : ALL_METHOD_KEYS.filter((m) => draftMethods.value.includes(m)).join(','),
  }
  const list = [...sites.value]
  const isNew = editingIndex.value === null
  if (isNew) list.push(site)
  else list[editingIndex.value as number] = site
  if (!(await persist(list))) return
  appStore.showSuccess(t('admin.sites.saved'))
  if (isNew) {
    // 新站点保存后留在弹窗里，接着配收款账户
    editingIndex.value = sites.value.length - 1
    draft.value = toForm(sites.value[editingIndex.value])
    activeTab.value = 'stripe'
  } else {
    draft.value = toForm(sites.value[editingIndex.value as number])
  }
}

async function deleteSite() {
  const index = deletingIndex.value
  deletingIndex.value = null
  if (index === null) return
  const list = sites.value.filter((_, i) => i !== index)
  if (await persist(list)) appStore.showSuccess(t('admin.sites.deleted'))
}

onMounted(load)
</script>
