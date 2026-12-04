/**
 * Stripe accounts of the open sites (open-site recharge feature, separate from
 * the regular payment providers). Secrets are write-only: the API returns a
 * hint of the secret key and whether a webhook secret is set.
 */
import { apiClient } from '../client'

export interface OpenSiteAccount {
  id: string
  name: string
  domains: string
  publishable_key: string
  secret_key_hint: string
  webhook_secret_set: boolean
  currency: string
  credit_rate: number
  egress_proxy: string
  enabled: boolean
  created_at: number
}

export interface OpenSiteAccountInput {
  name: string
  domains: string
  publishable_key: string
  /** 留空 = 不修改（编辑时） */
  secret_key: string
  webhook_secret: string
  currency: string
  credit_rate: number
  egress_proxy: string
  enabled: boolean
}

export async function listOpenSiteAccounts(): Promise<OpenSiteAccount[]> {
  const { data } = await apiClient.get<{ accounts: OpenSiteAccount[] }>('/admin/settings/open-site-accounts')
  return data.accounts || []
}

export async function createOpenSiteAccount(input: OpenSiteAccountInput): Promise<OpenSiteAccount> {
  const { data } = await apiClient.post<{ account: OpenSiteAccount }>('/admin/settings/open-site-accounts', input)
  return data.account
}

export async function updateOpenSiteAccount(id: string, input: OpenSiteAccountInput): Promise<OpenSiteAccount> {
  const { data } = await apiClient.put<{ account: OpenSiteAccount }>(`/admin/settings/open-site-accounts/${encodeURIComponent(id)}`, input)
  return data.account
}

export async function deleteOpenSiteAccount(id: string): Promise<void> {
  await apiClient.delete(`/admin/settings/open-site-accounts/${encodeURIComponent(id)}`)
}
