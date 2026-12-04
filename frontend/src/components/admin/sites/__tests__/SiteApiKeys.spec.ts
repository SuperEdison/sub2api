import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'

enableAutoUnmount(afterEach)

const listOpenApiKeys = vi.hoisted(() => vi.fn())
const createOpenApiKey = vi.hoisted(() => vi.fn())
const updateOpenApiKey = vi.hoisted(() => vi.fn())
const appStore = vi.hoisted(() => ({ showSuccess: vi.fn(), showError: vi.fn() }))

vi.mock('@/api/admin/openApiKeys', () => ({ listOpenApiKeys, createOpenApiKey, updateOpenApiKey, resetOpenApiKey: vi.fn(), deleteOpenApiKey: vi.fn() }))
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

import SiteApiKeys from '../SiteApiKeys.vue'

describe('SiteApiKeys', () => {
  beforeEach(() => {
    listOpenApiKeys.mockReset().mockResolvedValue([
      { id: 'k1', name: 'BD A', domains: 'skillrun.app', key_prefix: 's2o_aaaa', ip_whitelist: '', notify_url: '', notify_secret: 'whsec_open_abcdefghijklmnop', enabled: true, created_at: 1 },
      { id: 'k2', name: 'Other', domains: 'sichupian.com', key_prefix: 's2o_bbbb', ip_whitelist: '', notify_url: '', notify_secret: '', enabled: true, created_at: 1 },
    ])
    createOpenApiKey.mockReset().mockResolvedValue({ key: { id: 'k3', name: 'New', domains: 'skillrun.app', key_prefix: 's2o_cccc', ip_whitelist: '203.0.113.9', notify_url: 'https://dev.example.com/n', notify_secret: 'whsec_open_x', enabled: true, created_at: 2 }, secret: 's2o_secret' })
    updateOpenApiKey.mockReset().mockImplementation(async (_id, payload) => ({ id: 'k1', key_prefix: 's2o_aaaa', created_at: 1, ...payload }))
  })

  it('creates a key bound to the site with its IP whitelist and shows the secret once', async () => {
    const wrapper = mount(SiteApiKeys, { props: { domains: 'skillrun.app' }, global: { stubs: { ConfirmDialog: true, TotpStepUpDialog: true } } })
    await flushPromises()
    expect(wrapper.findAll('[data-testid="site-api-key"]')).toHaveLength(1)

    await wrapper.get('[data-testid="site-api-key-name"]').setValue('New')
    await wrapper.get('[data-testid="site-api-key-new-ips"]').setValue('203.0.113.9')
    await wrapper.get('[data-testid="site-api-key-new-notify"]').setValue(' https://dev.example.com/n ')
    await wrapper.get('[data-testid="site-api-key-create"]').trigger('click')
    await flushPromises()

    expect(createOpenApiKey).toHaveBeenCalledWith('New', 'skillrun.app', '203.0.113.9', 'https://dev.example.com/n')
    expect(wrapper.get('[data-testid="site-api-key-secret"]').text()).toContain('s2o_secret')
  })

  it('saves an edited IP whitelist and callback URL', async () => {
    const wrapper = mount(SiteApiKeys, { props: { domains: 'skillrun.app' }, global: { stubs: { ConfirmDialog: true, TotpStepUpDialog: true } } })
    await flushPromises()
    expect(wrapper.get('[data-testid="site-api-key"]').text()).toContain('whsec_open_abcd…')

    await wrapper.get('[data-testid="site-api-key-ips"]').setValue('198.51.100.0/24')
    await wrapper.get('[data-testid="site-api-key-notify"]').setValue('https://dev.example.com/notify')
    await wrapper.get('[data-testid="site-api-key"] .btn-primary').trigger('click')
    await flushPromises()

    expect(updateOpenApiKey).toHaveBeenCalledWith('k1', expect.objectContaining({ ip_whitelist: '198.51.100.0/24', notify_url: 'https://dev.example.com/notify', domains: 'skillrun.app' }))
  })
})
