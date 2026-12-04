import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, shallowMount } from '@vue/test-utils'

enableAutoUnmount(afterEach)
afterEach(() => { vi.useRealTimers() })

const routeState = vi.hoisted(() => ({ params: { token: 'tok_1' } as Record<string, string>, query: {} as Record<string, string> }))
const getOpenPayOrder = vi.hoisted(() => vi.fn())

vi.mock('vue-router', async () => {
  const actual = await vi.importActual<typeof import('vue-router')>('vue-router')
  return { ...actual, useRoute: () => routeState }
})
vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key, locale: { value: 'en' } }) }
})
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ siteName: 'SkillRun', siteLogo: '' }) }))
vi.mock('@/api/openPay', () => ({ getOpenPayOrder }))

import OpenPayView from '../OpenPayView.vue'
import StripeCashierPanel from '@/components/payment/StripeCashierPanel.vue'

function payOrder(overrides: Record<string, unknown> = {}) {
  return {
    order_no: 'OR9',
    pay_amount: 10,
    currency: 'USD',
    status: 'PENDING',
    expires_at: '2099-01-01T00:00:00Z',
    client_secret: 'pi_9_secret',
    publishable_key: 'pk_test_brand',
    methods: ['apple_pay', 'card'],
    ...overrides,
  }
}

function mountView() {
  return shallowMount(OpenPayView, { global: { stubs: { Icon: true } } })
}

describe('OpenPayView', () => {
  beforeEach(() => {
    routeState.params = { token: 'tok_1' }
    routeState.query = {}
    getOpenPayOrder.mockReset()
  })

  it('shows the brand cashier with the order\'s own Stripe account', async () => {
    getOpenPayOrder.mockResolvedValue(payOrder())
    const wrapper = mountView()
    await flushPromises()

    expect(getOpenPayOrder).toHaveBeenCalledWith('tok_1')
    expect(wrapper.get('[data-testid="open-pay-brand"]').text()).toContain('SkillRun')
    const panel = wrapper.findComponent(StripeCashierPanel)
    expect(panel.props('clientSecret')).toBe('pi_9_secret')
    expect(panel.props('publishableKey')).toBe('pk_test_brand')
    expect(panel.props('returnUrl')).toBe(`${window.location.origin}/pay/tok_1`)
    expect(panel.props('methods')).toEqual(['apple_pay', 'card'])
  })

  it('waits for the top-up to be credited after paying', async () => {
    vi.useFakeTimers()
    getOpenPayOrder.mockResolvedValueOnce(payOrder())
    const wrapper = mountView()
    await flushPromises()

    getOpenPayOrder.mockResolvedValueOnce(payOrder({ status: 'PAID', client_secret: undefined }))
    getOpenPayOrder.mockResolvedValueOnce(payOrder({ status: 'COMPLETED', client_secret: undefined }))
    wrapper.findComponent(StripeCashierPanel).vm.$emit('success')
    await flushPromises()
    expect(wrapper.find('[data-testid="open-pay-confirming"]').exists()).toBe(true)

    await vi.advanceTimersByTimeAsync(3000)
    expect(wrapper.find('[data-testid="open-pay-confirming"]').exists()).toBe(true)
    await vi.advanceTimersByTimeAsync(3000)
    expect(wrapper.find('[data-testid="open-pay-success"]').exists()).toBe(true)
  })

  it('confirms after returning from a 3DS redirect', async () => {
    routeState.query = { redirect_status: 'succeeded' }
    getOpenPayOrder.mockResolvedValue(payOrder())
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.find('[data-testid="open-pay-confirming"]').exists()).toBe(true)
    expect(wrapper.findComponent(StripeCashierPanel).exists()).toBe(false)
  })

  it('shows a closed order instead of the cashier', async () => {
    getOpenPayOrder.mockResolvedValue(payOrder({ status: 'EXPIRED', client_secret: undefined }))
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.find('[data-testid="open-pay-closed"]').exists()).toBe(true)
    expect(wrapper.findComponent(StripeCashierPanel).exists()).toBe(false)
  })

  it('shows an invalid link message when the token is rejected', async () => {
    getOpenPayOrder.mockRejectedValue(new Error('pay link is invalid'))
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.find('[data-testid="open-pay-invalid"]').exists()).toBe(true)
  })
})
