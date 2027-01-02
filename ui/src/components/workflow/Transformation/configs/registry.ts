import type { ComponentType } from 'react'

// data
import { MappingConfig } from './data/MappingConfig'
import { FilterConfig } from './data/FilterConfig'
import { SetFieldsConfig } from './data/SetFieldsConfig'
import { AggregateConfig } from './data/AggregateConfig'
import { MaskConfig } from './data/MaskConfig'
import { AdvancedConfig } from './data/AdvancedConfig'
import { PipelineConfig } from './data/PipelineConfig'
import { ValidatorConfig } from './data/ValidatorConfig'
import { CharMapConfig } from './data/CharMapConfig'
import { DataConversionConfig } from './data/DataConversionConfig'
import { SamplingConfig } from './data/SamplingConfig'
import { UnpivotConfig } from './data/UnpivotConfig'
import { PivotConfig } from './data/PivotConfig'
import { SCDConfig } from './data/SCDConfig'
import { FilterDataConfig } from './data/FilterDataConfig'

// enrichment
import { LookupConfig } from './enrichment/LookupConfig'
import { DBLookupConfig } from './enrichment/DBLookupConfig'
import { SQLConfig } from './enrichment/SQLConfig'
import { FuzzyLookupConfig } from './enrichment/FuzzyLookupConfig'
import { TermExtractionConfig } from './enrichment/TermExtractionConfig'
import { APILookupConfig } from './enrichment/APILookupConfig'
import { PanmailProvidersConfig } from './enrichment/PanmailProvidersConfig'
import { MetisDecideConfig } from './enrichment/MetisDecideConfig'
import { RedisLookupConfig } from './enrichment/RedisLookupConfig'
import { RedisSetConfig } from './enrichment/RedisSetConfig'
import { ShortLinkConfig } from './enrichment/ShortLinkConfig'
import { AIConfig } from './enrichment/AIConfig'

// ai
import { AIPromptConfig } from './ai/AIPromptConfig'
import { AIExtractConfig } from './ai/AIExtractConfig'
import { AISummarizeConfig } from './ai/AISummarizeConfig'
import { AITranslateConfig } from './ai/AITranslateConfig'
import { AIEmbedConfig } from './ai/AIEmbedConfig'
import { AIClassifyConfig } from './ai/AIClassifyConfig'
import { AIRetrieveConfig } from './ai-retrieve/AIRetrieveConfig'
import { MimirAskConfig } from './ai-retrieve/MimirAskConfig'
import { AIAgentConfig } from './ai-agent/AIAgentConfig'
import { BrowserRobotConfig } from './browser-robot/BrowserRobotConfig'
// machine learning
import { MLPredictConfig } from './ml/MLPredictConfig'
import { MLFeedbackConfig } from './ml/MLFeedbackConfig'
import { MLTrainConfig } from './ml/MLTrainConfig'
import { MLRecommendBuildConfig } from './ml/MLRecommendBuildConfig'
// feature engineering
import { ScaleConfig } from './features/ScaleConfig'
import { EncodeConfig } from './features/EncodeConfig'
import { BucketizeConfig } from './features/BucketizeConfig'
import { RollingConfig } from './features/RollingConfig'
import { AnomalyScoreConfig } from './features/AnomalyScoreConfig'

// structure, parsing and reference data
import { FlattenConfig } from './structure/FlattenConfig'
import { ExplodeConfig } from './structure/ExplodeConfig'
import { ParseFieldConfig } from './structure/ParseFieldConfig'
import { ReadFileConfig } from './structure/ReadFileConfig'
import { TemplateRenderConfig } from './structure/TemplateRenderConfig'
import { FieldDiffConfig } from './structure/FieldDiffConfig'
import { ReferenceLookupConfig } from './structure/ReferenceLookupConfig'
import { GeoConfig } from './structure/GeoConfig'

// logic
import { ConditionConfig } from './logic/ConditionConfig'
import { SwitchConfig } from './logic/SwitchConfig'
import { RouterConfig } from './logic/RouterConfig'
import { WaitConfig } from './logic/WaitConfig'
import { SubflowCallConfig } from './logic/SubflowCallConfig'
import { SubflowInputConfig } from './logic/SubflowInputConfig'
import { SubflowReturnConfig } from './logic/SubflowReturnConfig'
import { JoinConfig } from './logic/JoinConfig'
import { ForeachConfig } from './logic/ForeachConfig'
import { CollectConfig } from './logic/CollectConfig'
import { CircuitBreakerConfig } from './logic/CircuitBreakerConfig'
import { ApprovalConfig } from './logic/ApprovalConfig'
import { StatefulConfig } from './logic/StatefulConfig'
import { LogConfig } from './logic/LogConfig'
import { MulticastConfig } from './logic/MulticastConfig'
import { RateLimitConfig } from './logic/RateLimitConfig'
import { JoinFieldsConfig } from './logic/JoinFieldsConfig'

// script
import { LuaConfig } from './script/LuaConfig'
import { WasmConfig } from './script/WasmConfig'

// security
import { EncryptConfig } from './security/EncryptConfig'

// util / quality
import { DeduplicateConfig } from './util/DeduplicateConfig'
import { StatValidatorConfig } from './quality/StatValidatorConfig'
import { RowCountConfig } from './quality/RowCountConfig'
import { AuditConfig } from './quality/AuditConfig'
import { DQScorerConfig } from './quality/DQScorerConfig'

/**
 * Every prop a config component may receive. Components declare only the ones
 * they use; the dispatcher always passes the whole set.
 */
export interface TransformConfigProps {
  config: any
  updateNodeConfig: (id: string, config: any) => void
  nodeId: string
  availableFields?: any[]
  fieldPaths?: string[]
  sources?: any[]
  incomingPayload?: any
  onTest?: () => void
  testing?: boolean
  addField?: (...args: any[]) => void
  onAddFromSource?: (...args: any[]) => void
  testLookup?: () => void
  /** What the last testLookup said, kept on screen by editors that show it. */
  lastTest?: { ok: boolean; message: string } | null
  /** The resolved `transType`, for editors that serve more than one. */
  transType?: string
  /**
   * The node's own `type`. An editor registered in both maps below serves two
   * different nodes — `foreach` is a transformation on one path and an
   * execution-level fan-out on the other — and `transType` cannot tell them
   * apart, because it falls back to the node type when no subtype is set.
   */
  nodeType?: string
}

// Components accept a subset of TransformConfigProps, so the registry stores
// them as accepting `any`. The dispatcher always supplies the full set, and
// each component's own prop interface remains the checked contract at its
// definition site.
type ConfigComponent = ComponentType<any>

/**
 * Maps a transformation subtype to the component that configures it.
 *
 * This replaced a 593-line `switch` preceded by a chain of
 * `if (node.type === …)` checks — two dispatch mechanisms for one decision.
 * With a registry, adding a transformation means adding a file and one entry
 * here, and never editing the form itself.
 *
 * Keys are `transType` values (see nodeCategories.ts).
 */
export const TRANSFORM_CONFIGS: Record<string, ConfigComponent> = {
  // data shaping
  mapping: MappingConfig,
  filter: FilterConfig,
  filter_data: FilterDataConfig,
  set: SetFieldsConfig,
  aggregate: AggregateConfig,
  mask: MaskConfig,
  encrypt: EncryptConfig,
  decrypt: EncryptConfig,
  pii_masking: MaskConfig,
  mask_emails: MaskConfig,
  advanced: AdvancedConfig,
  pipeline: PipelineConfig,
  validator: ValidatorConfig,
  validate: ValidatorConfig,
  char_map: CharMapConfig,
  data_conversion: DataConversionConfig,
  sampling: SamplingConfig,
  unpivot: UnpivotConfig,
  pivot: PivotConfig,
  scd: SCDConfig,

  // enrichment
  lookup: LookupConfig,
  db_lookup: DBLookupConfig,
  execute_sql: SQLConfig,
  fuzzy_lookup: FuzzyLookupConfig,
  term_extraction: TermExtractionConfig,
  api_lookup: APILookupConfig,
  redis_lookup: RedisLookupConfig,
  redis_set: RedisSetConfig,
  panmail_providers: PanmailProvidersConfig,
  metis_decide: MetisDecideConfig,
  short_link: ShortLinkConfig,
  // The AI palette replaced these two; they stay so saved workflows open.
  ai_enrichment: AIConfig,
  ai_mapper: AIConfig,

  // ai (pkg/comm/transformer/genai)
  ai_prompt: AIPromptConfig,
  ai_extract: AIExtractConfig,
  ai_summarize: AISummarizeConfig,
  ai_translate: AITranslateConfig,
  ai_embed: AIEmbedConfig,
  ai_retrieve: AIRetrieveConfig,
  mimir_ask: MimirAskConfig,
  // machine learning
  ml_predict: MLPredictConfig,
  ml_feedback: MLFeedbackConfig,
  ml_train: MLTrainConfig,
  // feature engineering (pkg/comm/transformer/features)
  scale: ScaleConfig,
  encode: EncodeConfig,
  bucketize: BucketizeConfig,
  rolling: RollingConfig,
  anomaly_score: AnomalyScoreConfig,

  // structure & parsing (pkg/comm/transformer/structure)
  flatten: FlattenConfig,
  unflatten: FlattenConfig,
  parse_field: ParseFieldConfig,
  read_file: ReadFileConfig,
  template_render: TemplateRenderConfig,
  field_diff: FieldDiffConfig,
  // reference data and geometry
  reference_lookup: ReferenceLookupConfig,
  geo: GeoConfig,

  // logic & flow
  condition: ConditionConfig,
  switch: SwitchConfig,
  router: RouterConfig,
  wait: WaitConfig,
  join: JoinFieldsConfig,
  foreach: ForeachConfig,
  fanout: ForeachConfig,
  collect: CollectConfig,
  circuit_breaker: CircuitBreakerConfig,
  approval: ApprovalConfig,
  stateful: StatefulConfig,
  log: LogConfig,
  multicast: MulticastConfig,
  rate_limit: RateLimitConfig,

  // scripting
  lua: LuaConfig,
  wasm: WasmConfig,

  // quality & utility
  deduplicate: DeduplicateConfig,
  stat_validator: StatValidatorConfig,
  row_count: RowCountConfig,
  audit: AuditConfig,
  audit_fields: AuditConfig,
  dq_scorer: DQScorerConfig,
}

/**
 * Node types that carry their own editor regardless of transType — a `wait`
 * node is always configured by WaitConfig, whatever subtype it claims.
 */
export const NODE_TYPE_CONFIGS: Record<string, ConfigComponent> = {
  wait: WaitConfig,
  call_subflow: SubflowCallConfig,
  subflow_input: SubflowInputConfig,
  subflow_return: SubflowReturnConfig,
  join: JoinConfig,
  circuit_breaker: CircuitBreakerConfig,
  foreach: ForeachConfig,
  collect: CollectConfig,
  log: LogConfig,
  deduplicate: DeduplicateConfig,
  approval: ApprovalConfig,
  stateful: StatefulConfig,
  condition: ConditionConfig,
  switch: SwitchConfig,
  router: RouterConfig,
  multicast: MulticastConfig,
  validator: ValidatorConfig,
  ai_classify: AIClassifyConfig,
  ai_agent: AIAgentConfig,
  browser_robot: BrowserRobotConfig,
  explode: ExplodeConfig,
  ml_recommend_build: MLRecommendBuildConfig,
}

/**
 * Resolves the editor for a node. Node type wins over transType, matching the
 * previous dispatcher's ordering.
 */
export function resolveConfigComponent(
  nodeType?: string,
  transType?: string,
): ConfigComponent | undefined {
  if (nodeType && NODE_TYPE_CONFIGS[nodeType]) return NODE_TYPE_CONFIGS[nodeType]
  if (transType && TRANSFORM_CONFIGS[transType]) return TRANSFORM_CONFIGS[transType]
  return undefined
}
