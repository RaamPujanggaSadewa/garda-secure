import { useQuery } from '@tanstack/react-query'
import { apiGet } from '../../api/client'
import type { ClientOrg } from '../../types'

/** List of client companies; silently empty when the caller is not a vendor admin (TAQ-25). */
export function useClients() {
  return useQuery({
    queryKey: ['clients'],
    queryFn: () => apiGet<ClientOrg[]>('/clients'),
    retry: false,
    staleTime: 60_000,
  })
}
