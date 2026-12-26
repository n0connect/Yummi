import { QueryClient } from '@tanstack/react-query'

export function createAppQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        networkMode: 'always',
        retry: false,
        refetchIntervalInBackground: false,
      },
      mutations: {
        networkMode: 'always',
      },
    },
  })
}
