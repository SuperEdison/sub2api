<template>
  <div class="card" data-testid="domain-brands-settings">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
        {{ t('admin.settings.domainBrands.title') }}
      </h2>
      <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.settings.domainBrands.description') }}
      </p>
    </div>
    <div class="space-y-4 p-6">
      <p v-if="loading" class="text-sm text-gray-500 dark:text-gray-400">{{ t('common.loading') }}</p>
      <p v-else-if="loadError" class="text-sm text-red-600 dark:text-red-400">
        {{ t('admin.settings.domainBrands.loadFailed') }}
        <button type="button" class="ml-2 underline" @click="load">{{ t('admin.settings.domainBrands.retry') }}</button>
      </p>
      <template v-else>
        <p v-if="brands.length === 0" class="text-sm text-gray-500 dark:text-gray-400" data-testid="domain-brands-empty">
          {{ t('admin.settings.domainBrands.empty') }}
        </p>
        <div
          v-for="(brand, index) in brands"
          :key="index"
          class="space-y-4 rounded-lg border border-gray-200 p-4 dark:border-dark-600"
          data-testid="domain-brand-row"
        >
          <div class="flex items-center justify-between">
            <span class="text-sm font-medium text-gray-900 dark:text-white">
              {{ t('admin.settings.domainBrands.itemLabel', { n: index + 1 }) }}
            </span>
            <button type="button" class="btn btn-secondary btn-sm text-red-600" @click="brands.splice(index, 1)">
              {{ t('admin.settings.domainBrands.remove') }}
            </button>
          </div>

          <div>
            <label class="input-label">{{ t('admin.settings.domainBrands.domains') }} <span class="text-red-500">*</span></label>
            <input
              v-model="brand.domains"
              type="text"
              class="input font-mono text-sm"
              :placeholder="t('admin.settings.domainBrands.domainsPlaceholder')"
              data-testid="domain-brand-domains"
            />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.settings.domainBrands.domainsHint') }}</p>
          </div>

          <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
            <div v-for="field in textFields" :key="field.key">
              <label class="input-label">{{ t(field.label) }}</label>
              <input
                v-model="brand[field.key]"
                type="text"
                class="input"
                :placeholder="t('admin.settings.domainBrands.inheritPlaceholder')"
              />
              <p v-if="field.hint" class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t(field.hint) }}</p>
            </div>
          </div>

          <div>
            <label class="input-label">{{ t('admin.settings.domainBrands.siteLogo') }}</label>
            <ImageUpload
              v-model="brand.site_logo"
              mode="image"
              :upload-label="t('admin.settings.site.uploadImage')"
              :remove-label="t('admin.settings.site.remove')"
              :hint="t('admin.settings.site.logoHint')"
              :max-size="300 * 1024"
            />
          </div>

          <div>
            <label class="input-label">{{ t('admin.settings.domainBrands.homeContent') }}</label>
            <textarea
              v-model="brand.home_content"
              rows="4"
              class="input font-mono text-sm"
              :placeholder="t('admin.settings.domainBrands.inheritPlaceholder')"
            ></textarea>
          </div>
        </div>

        <div class="flex flex-wrap gap-2">
          <button type="button" class="btn btn-secondary" data-testid="domain-brand-add" @click="addBrand">
            {{ t('admin.settings.domainBrands.add') }}
          </button>
          <button type="button" class="btn btn-primary" :disabled="saving" data-testid="domain-brand-save" @click="save">
            {{ t('admin.settings.domainBrands.save') }}
          </button>
        </div>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import ImageUpload from '@/components/common/ImageUpload.vue'
import { getSiteDomainBrands, updateSiteDomainBrands, type SiteDomainBrand } from '@/api/admin/domainBrands'
import { useAppStore } from '@/stores'
import { extractApiErrorMessage } from '@/utils/apiError'

type BrandTextKey = 'site_name' | 'site_subtitle' | 'contact_info' | 'doc_url' | 'frontend_url' | 'product_name_prefix' | 'product_name_suffix'

const { t } = useI18n()
const appStore = useAppStore()

const brands = ref<Required<SiteDomainBrand>[]>([])
const loading = ref(true)
const loadError = ref(false)
const saving = ref(false)

const textFields: { key: BrandTextKey; label: string; hint?: string }[] = [
  { key: 'site_name', label: 'admin.settings.domainBrands.siteName' },
  { key: 'site_subtitle', label: 'admin.settings.domainBrands.siteSubtitle' },
  { key: 'contact_info', label: 'admin.settings.domainBrands.contactInfo' },
  { key: 'doc_url', label: 'admin.settings.domainBrands.docUrl' },
  { key: 'frontend_url', label: 'admin.settings.domainBrands.frontendUrl', hint: 'admin.settings.domainBrands.frontendUrlHint' },
  { key: 'product_name_prefix', label: 'admin.settings.domainBrands.productNamePrefix', hint: 'admin.settings.domainBrands.productNameHint' },
  { key: 'product_name_suffix', label: 'admin.settings.domainBrands.productNameSuffix' },
]

function toForm(brand: Partial<SiteDomainBrand> = {}): Required<SiteDomainBrand> {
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
  }
}

async function load() {
  loading.value = true
  loadError.value = false
  try {
    brands.value = (await getSiteDomainBrands()).map(toForm)
  } catch {
    loadError.value = true
  } finally {
    loading.value = false
  }
}

function addBrand() {
  brands.value.push(toForm())
}

async function save() {
  saving.value = true
  try {
    brands.value = (await updateSiteDomainBrands(brands.value)).map(toForm)
    appStore.showSuccess(t('admin.settings.domainBrands.saved'))
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('common.error')))
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>
