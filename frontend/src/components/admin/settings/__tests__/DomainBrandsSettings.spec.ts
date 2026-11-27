import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import DomainBrandsSettings from '../DomainBrandsSettings.vue'

const mocks = vi.hoisted(() => ({
  getBrands: vi.fn(),
  updateBrands: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn(),
}))

vi.mock('@/api/admin/domainBrands', () => ({
  getSiteDomainBrands: mocks.getBrands,
  updateSiteDomainBrands: mocks.updateBrands,
}))

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string, params?: Record<string, unknown>) => (params ? `${key}:${JSON.stringify(params)}` : key),
    locale: { value: 'en' },
  }),
}))

vi.mock('@/stores', () => ({
  useAppStore: () => ({ showSuccess: mocks.showSuccess, showError: mocks.showError }),
}))

function mountCard() {
  return mount(DomainBrandsSettings, { global: { stubs: { ImageUpload: true } } })
}

describe('DomainBrandsSettings', () => {
  beforeEach(() => {
    mocks.getBrands.mockReset().mockResolvedValue([{ domains: 'a.com', site_name: 'Alpha' }])
    mocks.updateBrands.mockReset().mockImplementation(async (brands: unknown) => brands)
    mocks.showSuccess.mockReset()
    mocks.showError.mockReset()
  })

  it('loads existing brands and saves the edited list', async () => {
    const wrapper = mountCard()
    await flushPromises()
    expect(wrapper.findAll('[data-testid="domain-brand-row"]')).toHaveLength(1)

    await wrapper.get('[data-testid="domain-brand-add"]').trigger('click')
    const domainInputs = wrapper.findAll('[data-testid="domain-brand-domains"]')
    expect(domainInputs).toHaveLength(2)
    await domainInputs[1].setValue('b.com')

    await wrapper.get('[data-testid="domain-brand-save"]').trigger('click')
    await flushPromises()

    const saved = mocks.updateBrands.mock.calls[0][0] as Array<{ domains: string; site_name: string }>
    expect(saved.map((b) => b.domains)).toEqual(['a.com', 'b.com'])
    expect(saved[0].site_name).toBe('Alpha')
    expect(mocks.showSuccess).toHaveBeenCalled()
  })

  it('shows the backend validation error when saving fails', async () => {
    mocks.updateBrands.mockRejectedValue(new Error('domain a.com is already used by brand #1'))
    const wrapper = mountCard()
    await flushPromises()
    await wrapper.get('[data-testid="domain-brand-save"]').trigger('click')
    await flushPromises()
    expect(mocks.showError).toHaveBeenCalled()
  })

  it('shows an empty state when no brand is configured', async () => {
    mocks.getBrands.mockResolvedValue([])
    const wrapper = mountCard()
    await flushPromises()
    expect(wrapper.find('[data-testid="domain-brands-empty"]').exists()).toBe(true)
  })
})
