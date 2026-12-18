import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { apiJson } from '../../../../api';

export interface UseTargetSchemaParams {
  sinkSchema?: any;
}

/**
 * The column names of the sink's target table, read from a sample row.
 *
 * Loaded through the query cache rather than an effect with its own abort
 * bookkeeping: a newer sink config supersedes the request for the old one, a
 * request still in flight is cancelled when the editor closes, and reopening
 * the same node reuses the answer instead of asking the sink again.
 */
export function useTargetSchema({ sinkSchema }: UseTargetSchemaParams) {
  const enabled = !!sinkSchema?.config?.table;
  const query = useQuery({
    queryKey: ['sink-sample-fields', sinkSchema],
    enabled,
    retry: false,
    // Keep the previous table's fields on screen while a changed sink loads.
    placeholderData: keepPreviousData,
    queryFn: async ({ signal }) => {
      const data = await apiJson<any>('/api/sinks/sample', {
        method: 'POST',
        body: JSON.stringify({
          sink: sinkSchema,
          table: sinkSchema.config.table,
        }),
        signal,
        headers: { 'Content-Type': 'application/json' },
      });
      return data?.after ? Object.keys(JSON.parse(data.after)) : [];
    },
  });

  const error = query.error ? ((query.error as Error).message || 'Failed to fetch target schema') : null;
  return {
    fields: query.data ?? [],
    loading: query.isFetching,
    error,
    refetch: () => { if (enabled) void query.refetch(); },
  };
}
