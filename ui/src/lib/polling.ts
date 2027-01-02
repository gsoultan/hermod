import { sourceUsesCDC } from '@/lib/sourceCdc'

/** Something a polling source can miss. */
export interface PollingLimit {
  title: string
  detail: string
  /** It is set up so that it does not work at all. */
  severe?: boolean
}

interface SourceLike { type: string; config?: Record<string, unknown> }

// The sources with no change log reader (internal/factory/factory.go): each
// asks its tables for rows above the last ID it read.
const POLLING = new Set(['mariadb', 'yugabyte', 'db2', 'cassandra', 'scylladb', 'sqlite', 'clickhouse'])
// Their query language cannot sort by any column.
const UNORDERED = new Set(['cassandra', 'scylladb'])

/** Whether this type of source reads rows by polling; Oracle does unless it uses LogMiner. */
export function pollsForRows({ type, config }: SourceLike): boolean {
  return POLLING.has(type) || (type === 'oracle' && config?.cdc_method !== 'logminer')
}

const insteadOf: Record<string, string> = {
  mariadb: ' To capture them, use the MySQL source type, which reads the binlog and works with MariaDB.',
  oracle: ' To capture them, choose LogMiner.',
}

/** What a source that polls can miss, most serious first; empty for one that does not poll. */
export function pollingLimits(source: SourceLike): PollingLimit[] {
  const { type, config } = source
  if (!pollsForRows(source) || !sourceUsesCDC(source)) return []
  const limits: PollingLimit[] = []
  const byRowNumber = type === 'sqlite'
  if (!byRowNumber && !String(config?.id_field ?? '').trim()) {
    limits.push({
      severe: true,
      title: 'No ID field is set',
      detail: 'Hermod reads the same row over and over and never gets to the next, and other tables wait behind the first that has one. Set it to a unique column that only grows, such as the primary key.',
    })
  }
  limits.push({
    title: 'Updates and deletes are never seen',
    detail: `Only new rows arrive: a row changed or deleted after Hermod read it stays as it was.${insteadOf[type] ?? ''}`,
  })
  if (UNORDERED.has(type)) {
    limits.push({
      title: 'Rows are not read in order',
      detail: 'The database cannot sort by any column, so rows are skipped unless the ID field is a clustering column and the table has a single partition.',
    })
  } else if (byRowNumber) {
    limits.push({
      title: 'A reused row number is skipped',
      detail: 'When the newest rows are deleted, SQLite gives their numbers to the next rows, which Hermod takes for ones it has read. A primary key with AUTOINCREMENT prevents it.',
    })
  } else {
    limits.push({
      title: 'Rows from before the first read can be skipped',
      detail: 'Hermod starts at whichever row the database returns first. Rows already in the table with a lower ID than that one are never read.',
    })
    limits.push({
      title: 'A row that arrives late is skipped',
      detail: 'When two transactions overlap and the one with the higher ID commits first, Hermod moves past the lower ID and never goes back. Two rows with the same ID count as one.',
    })
  }
  return limits
}
