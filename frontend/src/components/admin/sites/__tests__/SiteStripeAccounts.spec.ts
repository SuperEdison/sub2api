import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'

enableAutoUnmount(afterEach)

const listOpenSiteAccounts = vi.hoisted(() => vi.fn())
const createOpenSiteAccount = vi.hoisted(() => vi.fn())
const updateOpenSiteAccount = vi.hoisted(() => vi.fn())
const deleteOpenSiteAccount = vi.hoisted(() => vi.fn())
const appStore = vi.hoisted(() => ({ showSuccess: vi.fn(), showError: vi.fn() }))

vi.mock('@/api/admin/openSiteAccounts', () => ({ listOpenSiteAccounts, createOpenSiteAccount, updateOpenSiteAccount, deleteOpenSiteAccount }))
vi.mock('@/stores', () => ({ useAppStore: () => appStore }))
vi.mock('@/composables/useStepUp', () => ({
  useStepUp: () => ({ run: (fn: () => unknown) => fn() }),
  isStepUpBlocked: () => false,
  isStepUpCancelled: () => false,
  stepUpBlockReason: () => '',
}))
vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

import SiteStripeAccounts from '../SiteStripeAccounts.vue'

function mountAccounts(domains: string) {
  return mount(SiteStripeAccounts, { props: { domains }, global: { stubs: { ConfirmDialog: true, TotpStepUpDialog: true } } })
}

describe('SiteStripeAccounts', () => {
  beforeEach(() => {
    listOpenSiteAccounts.mockReset().mockResolvedValue([
      { id: 'acc1', name: 'SR main', domains: 'skillrun.app,other.com', publishable_key: 'pk_live_1', secret_key_hint: 'sk_live_…abcd', webhook_secret_set: true, currency: 'USD', credit_rate: 1, egress_proxy: '', enabled: true, created_at: 1 },
      { id: 'acc2', name: 'Other', domains: 'sichupian.com', publishable_key: 'pk_live_2', secret_key_hint: '', webhook_secret_set: false, currency: 'USD', credit_rate: 1, egress_proxy: '', enabled: true, created_at: 1 },
    ])
    createOpenSiteAccount.mockReset().mockResolvedValue({})
    updateOpenSiteAccount.mockReset().mockResolvedValue({})
  })

  it('shows only the accounts bound to this site with each account\'s webhook URL', async () => {
    const wrapper = mountAccounts('skillrun.app,www.skillrun.app')
    await flushPromises()

    const rows = wrapper.findAll('[data-testid="site-stripe-account"]')
    expect(rows).toHaveLength(1)
    expect(rows[0].text()).toContain('SR main')
    expect(rows[0].text()).toContain('sk_live_…abcd')
    expect(wrapper.get('[data-testid="site-stripe-webhook-url"]').text()).toBe('https://skillrun.app/api/v1/open/webhook/stripe/acc1')
  })

  it('creates an account bound to the site domains', async () => {
    const wrapper = mountAccounts('newbrand.com, www.newbrand.com')
    await flushPromises()
    expect(wrapper.find('[data-testid="site-stripe-empty"]').exists()).toBe(true)

    await wrapper.get('[data-testid="site-stripe-add"]').trigger('click')
    await wrapper.get('[data-testid="site-stripe-name"]').setValue('New Brand')
    await wrapper.get('[data-testid="site-stripe-pk"]').setValue(' pk_live_x ')
    await wrapper.get('[data-testid="site-stripe-sk"]').setValue('sk_live_x')
    await wrapper.get('[data-testid="site-stripe-whsec"]').setValue('whsec_x')
    await wrapper.get('[data-testid="site-stripe-rate"]').setValue('2')
    await wrapper.get('[data-testid="site-stripe-save"]').trigger('click')
    await flushPromises()

    expect(createOpenSiteAccount).toHaveBeenCalledWith(expect.objectContaining({
      name: 'New Brand',
      domains: 'newbrand.com,www.newbrand.com',
      publishable_key: 'pk_live_x',
      secret_key: 'sk_live_x',
      webhook_secret: 'whsec_x',
      currency: 'USD',
      credit_rate: 2,
      enabled: true,
    }))
  })

  it('edits an account without resending secrets or changing its domains', async () => {
    const wrapper = mountAccounts('skillrun.app')
    await flushPromises()

    await wrapper.get('[data-testid="site-stripe-edit"]').trigger('click')
    await wrapper.get('[data-testid="site-stripe-save"]').trigger('click')
    await flushPromises()

    const [id, input] = updateOpenSiteAccount.mock.calls[0]
    expect(id).toBe('acc1')
    expect(input.secret_key).toBe('')
    expect(input.webhook_secret).toBe('')
    expect(input.domains).toBe('skillrun.app,other.com')
  })
})
