/**
 * Per-domain branding (one site, several promotion domains).
 * Empty fields inherit the global site settings.
 */
import { apiClient } from '../client'

export interface SiteDomainBrand {
  domains: string
  site_name?: string
  site_logo?: string
  site_subtitle?: string
  contact_info?: string
  doc_url?: string
  home_content?: string
  frontend_url?: string
  product_name_prefix?: string
  product_name_suffix?: string
  /** 收银台支付方式（apple_pay,google_pay,card），空 = 全部 */
  cashier_methods?: string
}

export async function getSiteDomainBrands(): Promise<SiteDomainBrand[]> {
  const { data } = await apiClient.get<{ brands: SiteDomainBrand[] }>('/admin/settings/domain-brands')
  return data.brands || []
}

export async function updateSiteDomainBrands(brands: SiteDomainBrand[]): Promise<SiteDomainBrand[]> {
  const { data } = await apiClient.put<{ brands: SiteDomainBrand[] }>('/admin/settings/domain-brands', { brands })
  return data.brands || []
}
