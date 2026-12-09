import {
  folderPoolQueryOptions,
  saveFolderPool,
} from "@/lib/inventory/folder-pool-api"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

export function useFolderPoolBinding(
  id: string,
  open: boolean,
  onSaved: () => void
) {
  const queryClient = useQueryClient()
  const options = folderPoolQueryOptions(id)
  const binding = useQuery({ ...options, enabled: open })
  const save = useMutation({
    mutationFn: ({ pool, create }: { pool: string; create: boolean }) =>
      saveFolderPool(id, pool, create),
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: ["inventory", "folder-pool"],
      })
      onSaved()
    },
  })
  return { binding, save }
}
