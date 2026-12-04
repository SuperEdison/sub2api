import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'

enableAutoUnmount(afterEach)

const getSiteDomainBrands = vi.hoisted(() => vi.fn())
const updateSiteDomainBrands = vi.hoisted(() => vi.fn())
const listOpenApiKeys = vi.hoisted(() => vi.fn())
const listOpenSiteAccounts = vi.hoisted(() => vi.fn())
const appStore = vi.hoisted(() => ({ showSuccess: vi.fn(), showError: vi.fn() }))

vi.mock('@/api/admin/domainBrands', () => ({ getSiteDomainBrands, updateSiteDomainBrands }))
vi.mock('@/api/admin/openApiKeys', () => ({ listOpenApiKeys }))
vi.mock('@/api/admin/openSiteAccounts', () => ({ listOpenSiteAccounts }))
vi.mock('@/stores', () => ({ useAppStore: () => appStore }))
vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string, params?: Record<string, unknown>) => (params ? `${key}:${JSON.stringify(params)}` : key) }) }
})

import SitesView from '../SitesView.vue'

function mountView() {
  return mount(SitesView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        BaseDialog: { props: ['show', 'title'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' },
        ConfirmDialog: true,
        ImageUpload: true,
        SiteStripeAccounts: { props: ['domains'], template: '<div data-testid="stub-stripe">{{ domains }}</div>' },
        SiteApiKeys: { props: ['domains'], template: '<div data-testid="stub-api">{{ domains }}</div>' },
      },
    },
  })
}

describe('SitesView', () => {
  beforeEach(() => {
    getSiteDomainBrands.mockReset().mockResolvedValue([
      { domains: 'skillrun.app,www.skillrun.app', site_name: 'SkillRun', cashier_methods: 'apple_pay,card' },
      { domains: 'sichupian.com', site_name: '思初篇' },
    ])
    updateSiteDomainBrands.mockReset().mockImplementation(async (list) => list)
    listOpenApiKeys.mockReset().mockResolvedValue([{ id: 'k1', name: 'BD', domains: 'skillrun.app', key_prefix: 's2o_', enabled: true, created_at: 1 }])
    listOpenSiteAccounts.mockReset().mockResolvedValue([
      { id: 'a1', name: 'SR', domains: 'skillrun.app', enabled: true },
      { id: 'a2', name: 'off', domains: 'sichupian.com', enabled: false },
    ])
    appStore.showSuccess.mockReset()
    appStore.showError.mockReset()
  })

  it('lists each site with its Stripe accounts, API keys and cashier methods', async () => {
    const wrapper = mountView()
    await flushPromises()

    const cards = wrapper.findAll('[data-testid="site-card"]')
    expect(cards).toHaveLength(2)
    expect(cards[0].text()).toContain('SkillRun')
    expect(cards[0].text()).toContain('admin.sites.stripeCount:{"n":1}')
    expect(cards[0].text()).toContain('admin.sites.apiKeyCount:{"n":1}')
    expect(cards[0].text()).toContain('admin.sites.cashier.applePay / admin.sites.cashier.card')
    expect(cards[1].text()).toContain('admin.sites.noStripe')
  })

  it('adds a site, then moves on to its Stripe accounts', async () => {
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('[data-testid="sites-add"]').trigger('click')
    await wrapper.get('[data-testid="site-tab-stripe"]').trigger('click')
    expect(wrapper.find('[data-testid="site-save-first"]').exists()).toBe(true)

    await wrapper.get('[data-testid="site-tab-basic"]').trigger('click')
    await wrapper.get('[data-testid="site-domains"]').setValue('newbrand.com')
    await wrapper.get('[data-testid="site-field-site_name"]').setValue('New Brand')
    await wrapper.get('[data-testid="site-tab-cashier"]').trigger('click')
    await wrapper.get('[data-testid="site-method-apple_pay"]').setValue(false)
    await wrapper.get('[data-testid="site-save"]').trigger('click')
    await flushPromises()

    const saved = updateSiteDomainBrands.mock.calls[0][0]
    expect(saved).toHaveLength(3)
    expect(saved[2]).toMatchObject({ domains: 'newbrand.com', site_name: 'New Brand', cashier_methods: 'google_pay,card' })
    expect(wrapper.get('[data-testid="stub-stripe"]').text()).toBe('newbrand.com')
  })

  it('stores all cashier methods as unrestricted', async () => {
    const wrapper = mountView()
    await flushPromises()

    await wrapper.findAll('[data-testid="site-edit"]')[1].trigger('click')
    await wrapper.get('[data-testid="site-save"]').trigger('click')
    await flushPromises()

    expect(updateSiteDomainBrands.mock.calls[0][0][1].cashier_methods).toBe('')
  })

  it('refuses to save a site without any cashier method', async () => {
    const wrapper = mountView()
    await flushPromises()

    await wrapper.findAll('[data-testid="site-edit"]')[0].trigger('click')
    await wrapper.get('[data-testid="site-tab-cashier"]').trigger('click')
    await wrapper.get('[data-testid="site-method-apple_pay"]').setValue(false)
    await wrapper.get('[data-testid="site-method-card"]').setValue(false)
    await wrapper.get('[data-testid="site-save"]').trigger('click')
    await flushPromises()

    expect(updateSiteDomainBrands).not.toHaveBeenCalled()
    expect(appStore.showError).toHaveBeenCalledWith('admin.sites.cashier.atLeastOne')
  })
})
