import { useQuery } from '@tanstack/react-query'
import { countPendingMutations } from '@/lib/storage/repositories'

export function usePendingWrites() {
  const query = useQuery({
    queryKey: ['pending-mutations'],
    queryFn: countPendingMutations,
    staleTime: 0,
    refetchInterval: 10_000,
    refetchOnWindowFocus: true,
  })
  return { count: query.data ?? 0, isLoading: query.isLoading, refetch: query.refetch }
}
