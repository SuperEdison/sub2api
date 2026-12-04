import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'

enableAutoUnmount(afterEach)

type Handler = (event?: unknown) => void

function fakeElement() {
  const handlers: Record<string, Handler> = {}
  return {
    handlers,
    mount: vi.fn(),
    destroy: vi.fn(),
    on: vi.fn((event: string, cb: Handler) => { handlers[event] = cb }),
  }
}

const created = vi.hoisted(() => [] as Array<{ type: string; options: Record<string, any>; el: ReturnType<typeof fakeElement> }>)
const elements = vi.hoisted(() => ({ create: vi.fn() }))
const stripe = vi.hoisted(() => ({ elements: vi.fn(), confirmPayment: vi.fn() }))
const loadStripe = vi.hoisted(() => vi.fn())

vi.mock('@stripe/stripe-js/pure', () => ({ loadStripe }))
vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

import StripeCashierPanel from '../StripeCashierPanel.vue'

function mountPanel() {
  return mount(StripeCashierPanel, {
    props: { clientSecret: 'pi_1_secret', publishableKey: 'pk_test_a', payLabel: 'Pay $10', returnUrl: 'https://a.com/pay/t' },
  })
}

function lastCreated(type: string) {
  return [...created].reverse().find((c) => c.type === type)
}

describe('StripeCashierPanel', () => {
  beforeEach(() => {
    created.length = 0
    elements.create.mockReset().mockImplementation((type: string, options: Record<string, any>) => {
      const el = fakeElement()
      created.push({ type, options, el })
      return el
    })
    stripe.elements.mockReset().mockReturnValue(elements)
    stripe.confirmPayment.mockReset().mockResolvedValue({})
    loadStripe.mockReset().mockResolvedValue(stripe)
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (Windows NT 10.0) Chrome/120')
  })

  it('lists Apple Pay, Google Pay and card, and defaults to the card form on desktop', async () => {
    const wrapper = mountPanel()
    await flushPromises()

    expect(loadStripe).toHaveBeenCalledWith('pk_test_a')
    expect(stripe.elements).toHaveBeenCalledWith(expect.objectContaining({ clientSecret: 'pi_1_secret' }))
    for (const key of ['apple_pay', 'google_pay', 'card']) {
      expect(wrapper.find(`[data-testid="stripe-method-${key}"]`).exists()).toBe(true)
    }
    const card = lastCreated('payment')
    expect(card?.options.wallets).toEqual({ applePay: 'never', googlePay: 'never' })
    expect(lastCreated('expressCheckout')).toBeUndefined()
  })

  it('shows only the Apple Pay button when Apple Pay is chosen', async () => {
    const wrapper = mountPanel()
    await flushPromises()
    await wrapper.get('[data-testid="stripe-method-apple_pay"]').trigger('click')
    await flushPromises()

    const wallet = lastCreated('expressCheckout')
    expect(wallet?.options.paymentMethods).toMatchObject({ applePay: 'always', googlePay: 'never', link: 'never' })
    expect(created.find((c) => c.type === 'payment')?.el.destroy).toHaveBeenCalled()
  })

  it('shows only the Google Pay button when Google Pay is chosen', async () => {
    const wrapper = mountPanel()
    await flushPromises()
    await wrapper.get('[data-testid="stripe-method-google_pay"]').trigger('click')
    await flushPromises()

    expect(lastCreated('expressCheckout')?.options.paymentMethods).toMatchObject({ applePay: 'never', googlePay: 'always' })
  })

  it('explains when the chosen wallet is not available on this device', async () => {
    const wrapper = mountPanel()
    await flushPromises()
    await wrapper.get('[data-testid="stripe-method-apple_pay"]').trigger('click')
    await flushPromises()

    lastCreated('expressCheckout')!.el.handlers.ready({ availablePaymentMethods: { applePay: false, googlePay: true } })
    await flushPromises()
    expect(wrapper.find('[data-testid="stripe-wallet-unavailable"]').exists()).toBe(true)
  })

  it('confirms the payment from the wallet sheet and emits success', async () => {
    const wrapper = mountPanel()
    await flushPromises()
    await wrapper.get('[data-testid="stripe-method-google_pay"]').trigger('click')
    await flushPromises()

    lastCreated('expressCheckout')!.el.handlers.confirm()
    await flushPromises()
    expect(stripe.confirmPayment).toHaveBeenCalledWith(expect.objectContaining({
      elements,
      redirect: 'if_required',
      confirmParams: { return_url: 'https://a.com/pay/t' },
    }))
    expect(wrapper.emitted('success')).toHaveLength(1)
  })

  it('shows the Stripe error and does not emit success when the card is declined', async () => {
    stripe.confirmPayment.mockResolvedValue({ error: { message: 'Your card was declined.' } })
    const wrapper = mountPanel()
    await flushPromises()
    lastCreated('payment')!.el.handlers.ready()
    await flushPromises()

    await wrapper.get('[data-testid="stripe-cashier-pay"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="stripe-cashier-error"]').text()).toBe('Your card was declined.')
    expect(wrapper.emitted('success')).toBeUndefined()
  })

  it('defaults to Apple Pay on iPhone and Google Pay on Android', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) Version/17.0 Mobile Safari/604.1')
    mountPanel()
    await flushPromises()
    expect(lastCreated('expressCheckout')?.options.paymentMethods.applePay).toBe('always')

    created.length = 0
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (Linux; Android 14) Chrome/120 Mobile')
    mountPanel()
    await flushPromises()
    expect(lastCreated('expressCheckout')?.options.paymentMethods.googlePay).toBe('always')
  })

  it('only lists the methods enabled for the site', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) Version/17.0 Mobile Safari/604.1')
    const wrapper = mount(StripeCashierPanel, {
      props: { clientSecret: 'pi_1_secret', publishableKey: 'pk_test_a', payLabel: 'Pay', returnUrl: 'https://a.com/x', methods: ['google_pay', 'card'] },
    })
    await flushPromises()

    expect(wrapper.find('[data-testid="stripe-method-apple_pay"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="stripe-method-google_pay"]').exists()).toBe(true)
    // iPhone would default to Apple Pay, which this site turned off: fall back to card
    expect(lastCreated('payment')).toBeDefined()
    expect(lastCreated('expressCheckout')).toBeUndefined()
  })

  it('puts a fresh wallet button back after a failed Apple Pay attempt so it can be retried', async () => {
    stripe.confirmPayment.mockResolvedValueOnce({ error: { message: 'Card declined' } })
    const wrapper = mountPanel()
    await flushPromises()
    await wrapper.get('[data-testid="stripe-method-apple_pay"]').trigger('click')
    await flushPromises()

    const first = lastCreated('expressCheckout')!
    first.el.handlers.confirm()
    await flushPromises()

    const second = lastCreated('expressCheckout')!
    expect(second).not.toBe(first)
    expect(first.el.destroy).toHaveBeenCalled()
    expect(second.options.paymentMethods.applePay).toBe('always')
    expect(wrapper.get('[data-testid="stripe-cashier-error"]').text()).toBe('Card declined')
    expect(wrapper.emitted('success')).toBeUndefined()

    second.el.handlers.confirm()
    await flushPromises()
    expect(wrapper.emitted('success')).toHaveLength(1)
  })
})
