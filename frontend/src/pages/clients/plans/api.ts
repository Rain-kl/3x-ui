import { useQuery } from '@tanstack/react-query';
import { HttpUtil, SizeFormatter } from '@/utils';
import {
  PlanAccountSchema,
  PlanProductSchema,
  PlanCatalogSchema,
  type PlanChange,
  type PlanProduct,
} from '@/generated/zod';

const path = '/panel/api/clients/plans';
async function request(url: string, body?: unknown) {
  const res =
    body === undefined
      ? await HttpUtil.get(path + url, undefined, { silent: true })
      : await HttpUtil.post(path + url, body, {
          silent: true,
          headers: { 'Content-Type': 'application/json' },
        });
  if (!res?.success) throw new Error(res?.msg || 'Plan request failed');
  return res.obj;
}
export function useCatalog() {
  return useQuery({
    queryKey: ['traffic-plans'],
    queryFn: async () => PlanCatalogSchema.parse(await request('')),
    retry: false,
  });
}
export function useAccount(email: string) {
  return useQuery({
    queryKey: ['client-plan', email],
    queryFn: async () =>
      PlanAccountSchema.parse(await request('/account?email=' + encodeURIComponent(email))),
    enabled: !!email,
    retry: false,
    refetchInterval: 15000,
  });
}
export const saveProduct = async (p: PlanProduct) =>
  PlanProductSchema.parse(await request('/save', p));
export const order = async (c: PlanChange, commit: boolean) =>
  PlanAccountSchema.parse(await request(commit ? '/commit' : '/preview', c));
export const money = (cents: number) => '¥' + (cents / 100).toFixed(2);
export const bytes = (n: number) => SizeFormatter.sizeFormat(Math.max(n, 0));
export const date = (ms: number, zone: string) =>
  new Intl.DateTimeFormat('sv-SE', {
    timeZone: zone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).format(ms);
