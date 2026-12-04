/**
 * Open-site recharge pay link: resolves a signed pay link into the order shown
 * on the no-login cashier page.
 */
import { apiClient } from './client'

export type CashierMethod = 'apple_pay' | 'google_pay' | 'card'

export interface OpenPayOrder {
  order_no: string
  pay_amount: number
  currency: string
  /** PENDING / PAID / COMPLETED / EXPIRED / FAILED */
  status: string
  expires_at: string
  /** 最近一次付款失败原因（可在同一链接重试） */
  last_payment_error?: string
  client_secret?: string
  publishable_key?: string
  /** 站点收银台显示的支付方式（站点管理里配置） */
  methods: CashierMethod[]
}

export async function getOpenPayOrder(token: string): Promise<OpenPayOrder> {
  const { data } = await apiClient.get<OpenPayOrder>(`/open/pay/${encodeURIComponent(token)}`)
  return data
}
