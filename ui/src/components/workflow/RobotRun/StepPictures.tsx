import { useState } from 'react'
import { Group, Image, Modal, SimpleGrid, Stack, Text, UnstyledButton } from '@mantine/core'
import { isPicture } from './robotRun'

export interface StepPicture {
  label: string
  /** A data: URL. */
  image: string
}

/** What a step saw on screen, in order. A picture opens at full size. */
export function StepPictures({ pictures }: { pictures: StepPicture[] }) {
  const shown = pictures.filter((p) => isPicture(p.image))
  const [open, setOpen] = useState<number | null>(null)
  if (shown.length === 0) return null
  const current = open === null ? null : shown[open]
  return (
    <>
      <SimpleGrid type="container" cols={{ base: 1, '24rem': 2, '48rem': 3 }} spacing="sm" role="group" aria-label="Pictures">
        {shown.map((p, i) => (
          <UnstyledButton key={i} onClick={() => setOpen(i)} aria-label={`Open picture ${i + 1}: ${p.label}`}>
            <Stack gap={4}>
              <Image src={p.image} alt="" radius="sm" style={{ border: '1px solid var(--mantine-color-default-border)' }} />
              <Group gap={6} wrap="nowrap">
                <Text size="xs" c="dimmed">{i + 1}</Text>
                <Text size="xs" truncate title={p.label}>{p.label}</Text>
              </Group>
            </Stack>
          </UnstyledButton>
        ))}
      </SimpleGrid>
      <Modal opened={!!current} onClose={() => setOpen(null)} title={current?.label} size="80rem">
        {current && <Image src={current.image} alt={`The page after: ${current.label}`} fit="contain" />}
      </Modal>
    </>
  )
}
