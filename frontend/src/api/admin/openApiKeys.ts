/**
 * Open-API keys: partner keys bound to site domains. A key creates users by
 * email and tops them up on its own domain's Stripe account.
 * The secret is only returned on create / reset.
 */
import { apiClient } from '../client'

export interface OpenApiKey {
  id: string
  name: string
  domains: string
  key_prefix: string
  /** 允许调用的服务器 IP / CIDR，逗号分隔；空 = 不限 */
  ip_whitelist: string
  /** 回调地址（https），空 = 不回调 */
  notify_url: string
  /** 回调签名密钥，交给开发者验签 */
  notify_secret: string
  enabled: boolean
  created_at: number
}

export interface OpenApiKeyWithSecret {
  key: OpenApiKey
  secret: string
}

export async function listOpenApiKeys(): Promise<OpenApiKey[]> {
  const { data } = await apiClient.get<{ keys: OpenApiKey[] }>('/admin/settings/open-api-keys')
  return data.keys || []
}

export async function createOpenApiKey(name: string, domains: string, ipWhitelist = '', notifyUrl = ''): Promise<OpenApiKeyWithSecret> {
  const { data } = await apiClient.post<OpenApiKeyWithSecret>('/admin/settings/open-api-keys', { name, domains, ip_whitelist: ipWhitelist, notify_url: notifyUrl })
  return data
}

export async function updateOpenApiKey(id: string, payload: { name: string; domains: string; ip_whitelist: string; notify_url: string; enabled: boolean }): Promise<OpenApiKey> {
  const { data } = await apiClient.put<{ key: OpenApiKey }>(`/admin/settings/open-api-keys/${encodeURIComponent(id)}`, payload)
  return data.key
}

export async function resetOpenApiKey(id: string): Promise<OpenApiKeyWithSecret> {
  const { data } = await apiClient.post<OpenApiKeyWithSecret>(`/admin/settings/open-api-keys/${encodeURIComponent(id)}/reset`)
  return data
}

export async function deleteOpenApiKey(id: string): Promise<void> {
  await apiClient.delete(`/admin/settings/open-api-keys/${encodeURIComponent(id)}`)
}
