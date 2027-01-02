import { Anchor, Stack, Text } from '@mantine/core'
import { useDebouncedValue } from '@mantine/hooks'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo } from 'react'
import { canEstimate, estimateAI, formatCacheHits, formatCost, formatMicros, previewUsage, type AIEstimate } from '@/lib/aiCost'
import { formatTokens } from '@/lib/executions'

/** As long as the preview itself waits after an edit, so typing asks once. */
const ESTIMATE_DEBOUNCE_MS = 600

interface PreviewCostProps {
  transType: string
  config: Record<string, unknown>
  /** The sample the preview runs on; nothing is estimated without one. */
  input: unknown
  /** The last preview's result, for what it actually cost. */
  result: unknown
  vhost?: string
}

const tokens = (n: number) => n.toLocaleString('en-US')

/** The estimate in one sentence. */
function sentence(e: AIEstimate): string {
  if (e.cached) return 'The next run is free: its answer is in the answer cache.'
  const size = e.max_output_tokens
    ? `about ${tokens(e.input_tokens)} tokens in, up to ${tokens(e.max_output_tokens)} out`
    : `about ${tokens(e.input_tokens)} tokens`
  if (!e.priced) return `One run: ${size}.`
  const low = formatMicros(e.min_cost_micros, e.currency)
  const high = formatMicros(e.max_cost_micros, e.currency)
  return low === high ? `One run costs about ${high} (${size}).` : `One run costs between ${formatMicros(e.min_cost_micros)} and ${high} (${size}).`
}

/**
 * What previewing an AI node costs: an estimate before Run Preview is pressed,
 * and the real amount of the last run. Asking for the estimate calls no
 * provider, so it can follow every edit; the preview itself cannot.
 */
export function PreviewCost({ transType, config, input, result, vhost }: PreviewCostProps) {
  const body = useMemo(
    () => JSON.stringify({ transformation: { type: transType, config }, message: input ?? null, vhost }),
    [transType, config, input, vhost],
  )
  const [settled] = useDebouncedValue(body, ESTIMATE_DEBOUNCE_MS)
  const { data: estimate, error } = useQuery({
    queryKey: ['ai-estimate', settled],
    queryFn: ({ signal }) => estimateAI(JSON.parse(settled), signal),
    enabled: canEstimate(transType) && !!input && !!(config.connection || config.provider),
    retry: false,
    // A budget page edit changes the price, so an estimate is never reused.
    staleTime: 0,
    gcTime: 0,
  })
  // A run may have put its answer in the cache, which makes the next one free.
  const queryClient = useQueryClient()
  useEffect(() => {
    if (result) queryClient.invalidateQueries({ queryKey: ['ai-estimate'] })
  }, [result, queryClient])
  // What was estimated before the last edit is not what Run Preview would do.
  const current = settled === body ? estimate : undefined
  const used = useMemo(() => previewUsage(result, input), [result, input])

  return (
    <Stack gap={2} data-testid="preview-cost">
      <Text size="xs" c="dimmed">
        {current
          ? sentence(current)
          : error && settled === body
            ? (error as Error).message
            : 'Each run calls the AI provider, so it runs only when you press Run Preview.'}
        {current && !current.cached && !current.priced && (
          <> <Anchor size="xs" href="/ai/budget" target="_blank" rel="noreferrer">Set the model&apos;s price</Anchor> to see the cost.</>
        )}
      </Text>
      {used && (
        <Text size="xs">
          Last run: {used.calls
            ? [formatTokens(used), formatCost(used), formatCacheHits(used)].filter(Boolean).join(' · ')
            : 'free, from the answer cache'}
        </Text>
      )}
    </Stack>
  )
}
