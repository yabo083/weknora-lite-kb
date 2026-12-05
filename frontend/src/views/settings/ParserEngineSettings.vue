<template>
  <div class="parser-engine-settings">
    <div class="section-header">
      <h2>{{ $t('settings.parser.title') }}</h2>
      <p class="section-description">
        {{ $t('settings.parser.description') }}
      </p>
    </div>

    <div v-if="loading" class="loading-state">
      <t-loading size="small" />
      <span>{{ $t('settings.parser.loading') }}</span>
    </div>

    <div v-else-if="error" class="error-inline">
      <t-alert theme="error" :message="error">
        <template #operation>
          <t-button size="small" @click="loadAll">{{ $t('settings.parser.retry') }}</t-button>
        </template>
      </t-alert>
    </div>

    <template v-else>
      <div v-if="allEngines.length === 0" class="empty-state">
        <p class="empty-text">{{ $t('settings.parser.noEngineDetected') }}</p>
      </div>

      <template v-else>
        <!--
          主区 —— 本地内置与已就绪引擎：这些引擎当前可用，选中即可解析。
          区标题 + 卡片网格，卡片点击打开配置抽屉。
        -->
        <section v-if="primaryEngines.length" class="engine-section">
          <h3 class="engine-section__title">{{ $t('settings.parser.primarySectionTitle') }}</h3>
          <div class="engine-cards">
            <ParserEngineCard
              v-for="engine in primaryEngines"
              :key="engine.Name"
              :engine="engine"
              :name="getEngineDisplayName(engine.Name)"
              :description="getEngineDisplayDesc(engine.Name, engine.Description)"
              :available="true"
              :active="drawerVisible && currentEngine?.Name === engine.Name"
              :tags="formatTagLabels(engine)"
              :remaining-tags="formatTagRemaining(engine)"
              @select="openDrawer(engine)"
            />
          </div>
        </section>

        <!--
          次区 —— 未配置 / 可选的外部引擎：默认折叠，标题带数量角标。
          展开后卡片仍可点开配置抽屉；某个引擎一旦变为可用，会由分组
          计算自动移到主区。
        -->
        <section v-if="secondaryEngines.length" class="engine-section">
          <button
            type="button"
            class="engine-section__toggle"
            :aria-expanded="secondaryExpanded"
            @click="secondaryExpanded = !secondaryExpanded"
          >
            <t-icon
              :name="secondaryExpanded ? 'chevron-down' : 'chevron-right'"
              class="engine-section__caret"
            />
            <span class="engine-section__title">{{ $t('settings.parser.secondarySectionTitle') }}</span>
            <span class="engine-section__count">
              {{ $t('settings.parser.unconfiguredBadge', { count: secondaryEngines.length }) }}
            </span>
          </button>
          <div v-show="secondaryExpanded" class="engine-cards">
            <ParserEngineCard
              v-for="engine in secondaryEngines"
              :key="engine.Name"
              :engine="engine"
              :name="getEngineDisplayName(engine.Name)"
              :description="getEngineDisplayDesc(engine.Name, engine.Description)"
              :available="false"
              :active="drawerVisible && currentEngine?.Name === engine.Name"
              :tags="formatTagLabels(engine)"
              :remaining-tags="formatTagRemaining(engine)"
              @select="openDrawer(engine)"
            />
          </div>
        </section>
      </template>
    </template>

    <!-- 配置抽屉 — 用 SettingDrawer 包装，保持与 ModelEditorDialog 同款视觉/交互 -->
    <SettingDrawer
      v-model:visible="drawerVisible"
      :title="drawerTitle"
      :class="currentEngine ? `parser-engine-drawer parser-engine-drawer--${currentEngine.Name}` : 'parser-engine-drawer'"
      :hide-footer="!authStore.hasRole('admin') && !needsTestButton"
      :confirm-loading="saving"
      @confirm="onSave"
      @cancel="drawerVisible = false"
    >
      <!--
        Header icon — 与列表卡片同款中性徽章：1.75px 单色线性图标，
        按引擎类型（本地 / Office / 云端 / 视觉识别 / 网页）区分。
      -->
      <template v-if="currentEngine" #headerIcon>
        <ParserEngineIcon :engine="currentEngine.Name" :size="16" />
      </template>
      <!--
        Subtitle slot: 引擎描述 + 内联文档链接。我们把"参考资料"从一个
        独立 section 收回到头部副标题里 — 一个外链不值得占一整个 section。
      -->
      <template v-if="currentEngine" #subtitle>
        <span>{{ getEngineDisplayDesc(currentEngine.Name, currentEngine.Description) }}</span>
        <a
          v-if="engineDocLink(currentEngine.Name)"
          :href="engineDocLink(currentEngine.Name)"
          target="_blank"
          rel="noopener noreferrer"
          class="doc-link doc-link--inline"
        >
          {{ engineDocLabel(currentEngine.Name) }}
          <t-icon name="link" class="link-icon" />
        </a>
      </template>
      <!--
        Footer-left slot: 测试连接按钮 + 状态文案 — 主操作栏沿底边对齐，
        与 ModelEditorDialog 远程模型抽屉保持一致。仅在引擎有可校验的
        配置/状态时才挂载。
      -->
      <template v-if="needsTestButton" #footer-left>
        <t-button variant="outline" :loading="checking" @click="onCheck">
          <template #icon>
            <t-icon v-if="!checking && saveSuccess && checkMessage" name="check-circle-filled"
              class="status-icon available" />
            <t-icon v-else-if="!checking && checkMessage && !saveSuccess" name="close-circle-filled"
              class="status-icon unavailable" />
          </template>
          {{ checking ? $t('settings.parser.checking', $t('settings.parser.testConnection')) : $t('settings.parser.testConnection') }}
        </t-button>
        <span v-if="checkMessage" :class="['footer-test-message', saveSuccess ? 'success' : 'error']" :title="checkMessage">
          {{ checkMessage }}
        </span>
      </template>

      <div v-if="currentEngine">
        <!--
          Section 1 — 支持文件类型。放在内容开头作为引擎"能干什么"的
          一目了然概览，对所有引擎都有意义；与状态/配置区分开。
        -->
        <section
          v-if="currentEngine.FileTypes && currentEngine.FileTypes.length"
          class="setting-drawer__section"
        >
          <h4 class="setting-drawer__section-title">{{ $t('settings.parser.supportedFileTypes', '支持文件类型') }}</h4>
          <div class="file-types">
            <span v-for="ft in currentEngine.FileTypes" :key="ft" class="file-type-chip">
              {{ ft }}
            </span>
          </div>
        </section>

        <!--
          Section 2 — 状态信息（DocReader 连接 / WeKnoraCloud 凭证）
          只有有内容时才渲染，避免空 section 空底部分隔线。
        -->
        <section
          v-if="currentEngine.Name === 'builtin' || currentEngine.Name === 'weknoracloud'"
          class="setting-drawer__section"
        >
          <h4 class="setting-drawer__section-title">{{ $t('settings.parser.statusSection', '状态信息') }}</h4>

          <!-- builtin: DocReader 连接信息 -->
          <div v-if="currentEngine.Name === 'builtin'" class="docreader-block">
            <div class="status-line">
              <t-tag v-if="connected" theme="success" variant="light" size="small">
                {{ $t('settings.parser.connected') }}
              </t-tag>
              <t-tag v-else theme="danger" variant="light" size="small">
                {{ $t('settings.parser.disconnected') }}
              </t-tag>
              <t-tag theme="default" variant="light" size="small">
                {{ docreaderTransport === 'http' ? 'HTTP' : 'gRPC' }}
              </t-tag>
              <span v-if="docreaderAddrEnv" class="env-hint">
                {{ $t('settings.parser.currentAddr') }}: {{ docreaderAddrEnv }}
              </span>
            </div>
            <p class="form-desc">{{ $t('settings.parser.envVarHint') }}</p>
          </div>

          <!--
            weknoracloud: 凭证状态 — 不再用大块卡片。已配置 / 加载中 / 未配置
            统一用 inline alert：图标 + 一行文案 + 行尾跳转 link，体量
            匹配"一条信息"该有的样子。
          -->
          <template v-if="currentEngine.Name === 'weknoracloud'">
            <div v-if="wkcState === 'configured'" class="inline-alert inline-alert--ok">
              <t-icon name="check-circle-filled" class="inline-alert__icon" />
              <span>{{ $t('settings.weknoraCloud.credentialConfigured') }}</span>
            </div>
            <div v-else-if="wkcState === 'loading'" class="inline-alert">
              <t-icon name="loading" class="inline-alert__icon spinning" />
              <span>{{ $t('settings.weknoraCloud.checkingStatus') }}</span>
            </div>
            <div v-else class="inline-alert inline-alert--warn">
              <t-icon name="error-circle-filled" class="inline-alert__icon" />
              <span class="inline-alert__text">
                <span v-if="wkcState === 'expired'">{{ $t('settings.weknoraCloud.credentialExpired') }}</span>
                <span v-else>{{ $t('settings.weknoraCloud.unconfigured') }}</span>
              </span>
              <a class="inline-alert__action" @click="goToWkcSettings">
                {{ $t('settings.weknoraCloud.goToSettings') }}
                <t-icon name="chevron-right" />
              </a>
            </div>
          </template>
        </section>

        <!-- Section 3 — mineru 自建配置 -->
        <section v-if="currentEngine.Name === 'mineru'" class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">{{ $t('settings.parser.configSection', '配置') }}</h4>

          <div class="form-item">
            <label class="form-label">{{ t('settings.parser.selfHostedEndpoint') }}</label>
            <t-input
              v-model="config.mineru_endpoint"
              :placeholder="$t('settings.parser.mineruEndpointPlaceholder')"
              clearable
            />
            <p class="form-desc">{{ $t('settings.parser.mineruEndpointHint') }}</p>
          </div>
          <div class="form-item">
            <label class="form-label">API Key</label>
            <t-input
              v-model="config.mineru_server_api_key"
              type="password"
              :placeholder="$t('settings.parser.mineruServerApiKeyPlaceholder')"
              clearable
            >
              <template #prefix-icon><t-icon name="lock-on" /></template>
            </t-input>
            <p class="form-desc">{{ $t('settings.parser.mineruServerApiKeyHint') }}</p>
          </div>
          <div class="form-item">
            <label class="form-label">{{ $t('settings.parser.mineruTierLabel') }}</label>
            <t-select v-model="config.mineru_tier" :placeholder="$t('settings.parser.mineruTierDefault')" clearable>
              <t-option value="flash" :label="$t('settings.parser.mineruTierFlash')" />
              <t-option value="basic" :label="$t('settings.parser.mineruTierBasic')" />
              <t-option value="standard" :label="$t('settings.parser.mineruTierStandard')" />
              <t-option value="advanced" :label="$t('settings.parser.mineruTierAdvanced')" />
            </t-select>
            <p class="form-desc">{{ $t('settings.parser.mineruTierHint') }}</p>
          </div>
          <div class="form-item">
            <label class="form-label">{{ $t('settings.parser.parseMethodLabel') }}</label>
            <t-select v-model="config.mineru_parse_method">
              <t-option value="auto" :label="$t('settings.parser.parseMethodAuto')" />
              <t-option value="ocr" :label="$t('settings.parser.parseMethodOCR')" />
              <t-option value="txt" :label="$t('settings.parser.parseMethodText')" />
            </t-select>
            <p class="form-desc">{{ $t('settings.parser.parseMethodHint') }}</p>
          </div>
        </section>

        <section v-if="currentEngine.Name === 'mineru'" class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">{{ $t('settings.parser.mineruLegacySection') }}</h4>
          <p class="form-desc">{{ $t('settings.parser.mineruLegacySectionHint') }}</p>

          <div class="form-item">
            <label class="form-label">Backend</label>
            <t-select v-model="config.mineru_model" :placeholder="$t('settings.parser.defaultPipeline')" clearable>
              <t-option value="pipeline" label="pipeline" />
              <t-option value="vlm-auto-engine" label="vlm-auto-engine" />
              <t-option value="vlm-http-client" label="vlm-http-client" />
              <t-option value="hybrid-auto-engine" label="hybrid-auto-engine" />
              <t-option value="hybrid-http-client" label="hybrid-http-client" />
            </t-select>
          </div>
          <div class="form-item" v-if="config.mineru_model?.startsWith('hybrid-')">
            <label class="form-label">{{ $t('settings.parser.mineruEffortLabel') }}</label>
            <t-select v-model="config.mineru_effort" :placeholder="$t('settings.parser.mineruEffortDefault')" clearable>
              <t-option value="medium" label="medium" />
              <t-option value="high" label="high" />
            </t-select>
            <p class="form-desc">{{ $t('settings.parser.mineruEffortHint') }}</p>
          </div>
          <div class="form-item">
            <label class="form-label">vLLM {{ $t('settings.parser.serverUrl') }}</label>
            <t-input
              v-model="config.mineru_vlm_server_url"
              :placeholder="$t('settings.parser.vlmServerUrlPlaceholder')"
              clearable
            />
            <p class="form-desc">{{ $t('settings.parser.vlmServerUrlHint') }}</p>
          </div>
          <div class="form-item">
            <label class="form-label">{{ $t('settings.parser.featuresLabel', '识别选项') }}</label>
            <div class="form-toggles">
              <t-checkbox v-model="config.mineru_enable_formula">{{ $t('settings.parser.formulaRecognition') }}</t-checkbox>
              <t-checkbox v-model="config.mineru_enable_table">{{ $t('settings.parser.tableRecognition') }}</t-checkbox>
            </div>
          </div>
          <div class="form-item">
            <label class="form-label">{{ t('settings.parser.language') }}</label>
            <t-input
              v-model="config.mineru_language"
              :placeholder="$t('settings.parser.languagePlaceholder')"
              clearable
            />
          </div>
        </section>

        <!-- Section 3 — mineru_cloud 云 API 配置 -->
        <section v-if="currentEngine.Name === 'mineru_cloud'" class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">{{ $t('settings.parser.configSection', '配置') }}</h4>

          <div class="form-item">
            <label class="form-label required">API Key</label>
            <t-input
              v-model="config.mineru_api_key"
              type="password"
              :placeholder="$t('settings.parser.mineruCloudApiKeyPlaceholder')"
              clearable
            >
              <template #prefix-icon><t-icon name="lock-on" /></template>
            </t-input>
          </div>
          <div class="form-item">
            <label class="form-label">Model Version</label>
            <t-select v-model="config.mineru_cloud_model" :placeholder="$t('settings.parser.defaultPipeline')" clearable>
              <t-option value="pipeline" label="pipeline" />
              <t-option value="vlm" :label="$t('settings.parser.vlmLabel')" />
              <t-option value="MinerU-HTML" :label="$t('settings.parser.mineruHtmlLabel')" />
            </t-select>
          </div>
          <div class="form-item">
            <label class="form-label">{{ $t('settings.parser.featuresLabel', '识别选项') }}</label>
            <div class="form-toggles">
              <t-checkbox v-model="config.mineru_cloud_enable_formula">{{ $t('settings.parser.formulaRecognition') }}</t-checkbox>
              <t-checkbox v-model="config.mineru_cloud_enable_table">{{ $t('settings.parser.tableRecognition') }}</t-checkbox>
              <t-checkbox v-model="config.mineru_cloud_enable_ocr">OCR</t-checkbox>
            </div>
          </div>
          <div class="form-item">
            <label class="form-label">{{ t('settings.parser.language') }}</label>
            <t-input
              v-model="config.mineru_cloud_language"
              :placeholder="$t('settings.parser.languagePlaceholder')"
              clearable
            />
          </div>
        </section>

        <!-- Section 3 — paddleocr_vl 自建配置 -->
        <section v-if="currentEngine.Name === 'paddleocr_vl'" class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">{{ $t('settings.parser.configSection', '配置') }}</h4>

          <div class="form-item">
            <label class="form-label required">{{ t('settings.parser.selfHostedEndpoint') }}</label>
            <t-input
              v-model="config.paddleocr_vl_endpoint"
              :placeholder="$t('settings.parser.paddleocrVlEndpointPlaceholder')"
              clearable
            />
            <p class="form-desc">{{ $t('settings.parser.paddleocrVlEndpointHint') }}</p>
          </div>
          <div class="form-item">
            <label class="form-label">{{ $t('settings.parser.featuresLabel', '识别选项') }}</label>
            <div class="form-toggles">
              <t-checkbox v-model="config.paddleocr_vl_use_seal_recognition">{{ $t('settings.parser.sealRecognition') }}</t-checkbox>
              <t-checkbox v-model="config.paddleocr_vl_use_chart_recognition">{{ $t('settings.parser.chartRecognition') }}</t-checkbox>
            </div>
          </div>
        </section>

        <!-- Section 3 — paddleocr_vl_cloud 云 API 配置 -->
        <section v-if="currentEngine.Name === 'paddleocr_vl_cloud'" class="setting-drawer__section">
          <h4 class="setting-drawer__section-title">{{ $t('settings.parser.configSection', '配置') }}</h4>

          <div class="form-item">
            <label class="form-label required">Token</label>
            <t-input
              v-model="config.paddleocr_vl_cloud_token"
              type="password"
              :placeholder="$t('settings.parser.paddleocrVlCloudTokenPlaceholder')"
              clearable
            >
              <template #prefix-icon><t-icon name="lock-on" /></template>
            </t-input>
          </div>
          <div class="form-item">
            <label class="form-label">Model</label>
            <t-input
              v-model="config.paddleocr_vl_cloud_model"
              placeholder="PaddleOCR-VL-1.6"
              clearable
            />
          </div>
          <div class="form-item">
            <label class="form-label">{{ $t('settings.parser.featuresLabel', '识别选项') }}</label>
            <div class="form-toggles">
              <t-checkbox v-model="config.paddleocr_vl_cloud_use_seal_recognition">{{ $t('settings.parser.sealRecognition') }}</t-checkbox>
              <t-checkbox v-model="config.paddleocr_vl_cloud_use_chart_recognition">{{ $t('settings.parser.chartRecognition') }}</t-checkbox>
            </div>
          </div>
        </section>
      </div>
    </SettingDrawer>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { useUIStore } from '@/stores/ui'
import { useAuthStore } from '@/stores/auth'
import { MessagePlugin } from 'tdesign-vue-next'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import ParserEngineCard from './components/ParserEngineCard.vue'
import ParserEngineIcon from './components/ParserEngineIcon.vue'
import {
  groupParserEngines,
  parserEngineDescOverrideKey,
  parserEngineFormatTags,
  parserEngineNameOverrideKey,
  type ParserFormatTagSummary,
} from './parserEngineDisplay'
import {
  getParserEngines,
  getParserEngineConfig,
  updateParserEngineConfig,
  checkParserEngines,
  type ParserEngineInfo,
  type ParserEngineConfig,
} from '@/api/system'
import { getWeKnoraCloudStatus } from '@/api/model'

const { t } = useI18n()
const uiStore = useUIStore()
const authStore = useAuthStore()

const CONFIGURABLE_ENGINES = new Set(['mineru', 'mineru_cloud', 'paddleocr_vl', 'paddleocr_vl_cloud'])

/** 各解析引擎的项目/官方文档地址 */
const ENGINE_DOC_LINKS: Record<string, string> = {
  weknoracloud: 'https://developers.weixin.qq.com/doc/aispeech/knowledge/atomic_capability/atomic_interface.html',
  markitdown: 'https://github.com/microsoft/markitdown',
  mineru: 'https://github.com/opendatalab/MinerU',
  mineru_cloud: 'https://mineru.net/apiManage/docs',
  paddleocr_vl: 'https://github.com/PaddlePaddle/PaddleOCR',
  paddleocr_vl_cloud: 'https://aistudio.baidu.com/paddleocr',
}

/** 解析引擎配置默认值（与 DocReader/Python 侧一致） */
const DEFAULT_PARSER_CONFIG: ParserEngineConfig = {
  docreader_addr: '',
  docreader_transport: 'grpc',
  mineru_endpoint: '',
  mineru_api_key: '',
  mineru_server_api_key: '',
  mineru_tier: '',
  mineru_model: 'pipeline',
  mineru_effort: '',
  mineru_vlm_server_url: '',
  mineru_enable_formula: true,
  mineru_enable_table: true,
  mineru_parse_method: 'auto',
  mineru_enable_ocr: true,
  mineru_language: 'ch',
  mineru_cloud_model: 'pipeline',
  mineru_cloud_enable_formula: true,
  mineru_cloud_enable_table: true,
  mineru_cloud_enable_ocr: true,
  mineru_cloud_language: 'ch',
  paddleocr_vl_endpoint: '',
  paddleocr_vl_use_seal_recognition: true,
  paddleocr_vl_use_chart_recognition: false,
  paddleocr_vl_cloud_token: '',
  paddleocr_vl_cloud_model: 'PaddleOCR-VL-1.6',
  paddleocr_vl_cloud_use_seal_recognition: true,
  paddleocr_vl_cloud_use_chart_recognition: false,
}

const engines = ref<ParserEngineInfo[]>([])
const docreaderAddrEnv = ref('')
const docreaderTransport = ref<'grpc' | 'http'>('grpc')
const connected = ref(false)
const loading = ref(true)
const error = ref('')

const config = ref<ParserEngineConfig>({ ...DEFAULT_PARSER_CONFIG })
const saving = ref(false)
const saveMessage = ref('')
const saveSuccess = ref(false)
const checking = ref(false)
const checkMessage = ref('')

const hasBuiltinEngine = computed(() => engines.value.some(e => e.Name === 'builtin'))

const drawerVisible = ref(false)
const currentEngine = ref<ParserEngineInfo | null>(null)
const drawerTitle = computed(() => {
  return currentEngine.value ? getEngineDisplayName(currentEngine.value.Name) : ''
})

// SettingDrawer 头部图标走 #headerIcon 槽（与列表卡片同款的中性线性图标），
// 不再需要 t-icon name 兜底。

// Whether the footer test-connection button should appear. Engines without
// configurable fields and that aren't the builtin DocReader (whose connection
// status is the whole point of the drawer) skip the test affordance — for
// e.g. simple/markitdown there's nothing to validate beyond presence.
const needsTestButton = computed(() => {
  if (!currentEngine.value) return false
  return hasConfigFields(currentEngine.value.Name) || currentEngine.value.Name === 'builtin'
})

// 知识库专用构建：Python DocReader 只是可选服务，真正的「内置/本地」
// 解析在进程内（simple / anydoc），因此不能用「内置」称呼 builtin。
const KB_ONLY = import.meta.env.VITE_KB_ONLY === '1'

/** 后端未返回 builtin 时仍展示 DocReader 状态卡（不可用时进次区） */
const allEngines = computed<ParserEngineInfo[]>(() => {
  if (hasBuiltinEngine.value) return engines.value
  return [
    ...engines.value,
    {
      Name: 'builtin',
      Description: t('settings.parser.builtinDesc'),
      FileTypes: [],
      Available: connected.value,
      UnavailableReason: connected.value ? undefined : t('settings.parser.ensureDocreaderConnected'),
    },
  ]
})

const engineGroups = computed(() => groupParserEngines(allEngines.value, KB_ONLY))
const primaryEngines = computed(() => engineGroups.value.primary)
const secondaryEngines = computed(() => engineGroups.value.secondary)

const secondaryExpanded = ref(false)

const formatTagsByEngine = computed<Record<string, ParserFormatTagSummary>>(() => {
  const byName: Record<string, ParserFormatTagSummary> = {}
  for (const engine of allEngines.value) {
    byName[engine.Name] = parserEngineFormatTags(engine.FileTypes)
  }
  return byName
})

function formatTagLabels(engine: ParserEngineInfo): string[] {
  const tags = formatTagsByEngine.value[engine.Name]?.tags ?? []
  return tags.map((tag) => t(`settings.parser.formatTags.${tag}`))
}

function formatTagRemaining(engine: ParserEngineInfo): number {
  return formatTagsByEngine.value[engine.Name]?.remaining ?? 0
}

function hasConfigFields(engineName: string): boolean {
  return CONFIGURABLE_ENGINES.has(engineName)
}

function engineDocLink(name: string): string | undefined {
  return ENGINE_DOC_LINKS[name]
}

function engineDocLabel(_name: string): string {
  return t('settings.parser.docs')
}

function getEngineDisplayName(engineName: string): string {
  const overrideKey = parserEngineNameOverrideKey(engineName, KB_ONLY)
  if (overrideKey) return t(overrideKey)
  const key = `kbSettings.parser.engines.${engineName}.name`
  const translated = t(key)
  return translated !== key ? translated : engineName
}

function getEngineDisplayDesc(engineName: string, fallback: string): string {
  const overrideKey = parserEngineDescOverrideKey(engineName, KB_ONLY)
  if (overrideKey) return t(overrideKey)
  const key = `kbSettings.parser.engines.${engineName}.desc`
  const translated = t(key)
  return translated !== key ? translated : fallback
}

function openDrawer(engine: ParserEngineInfo) {
  currentEngine.value = engine
  drawerVisible.value = true
  saveMessage.value = ''
  checkMessage.value = ''
}

async function loadEngines() {
  try {
    const res = await getParserEngines()
    engines.value = res?.data ?? []
    docreaderAddrEnv.value = res?.docreader_addr ?? ''
    const transport = (res?.docreader_transport ?? 'grpc').toLowerCase()
    docreaderTransport.value = transport === 'http' ? 'http' : 'grpc'
    connected.value = res?.connected ?? (engines.value.length > 0)
  } catch (e: any) {
    error.value = e?.message || t('settings.parser.loadFailed')
    engines.value = []
    connected.value = false
  }
}

async function loadConfig() {
  try {
    const res = await getParserEngineConfig()
    const data = res?.data
    config.value = {
      docreader_addr: data?.docreader_addr ?? DEFAULT_PARSER_CONFIG.docreader_addr ?? '',
      docreader_transport: data?.docreader_transport ?? DEFAULT_PARSER_CONFIG.docreader_transport ?? 'grpc',
      mineru_endpoint: data?.mineru_endpoint ?? DEFAULT_PARSER_CONFIG.mineru_endpoint ?? '',
      mineru_api_key: data?.mineru_api_key ?? DEFAULT_PARSER_CONFIG.mineru_api_key ?? '',
      mineru_server_api_key: data?.mineru_server_api_key ?? DEFAULT_PARSER_CONFIG.mineru_server_api_key ?? '',
      mineru_tier: data?.mineru_tier ?? DEFAULT_PARSER_CONFIG.mineru_tier ?? '',
      mineru_model: data?.mineru_model ?? DEFAULT_PARSER_CONFIG.mineru_model ?? '',
      mineru_effort: data?.mineru_effort ?? DEFAULT_PARSER_CONFIG.mineru_effort ?? '',
      mineru_vlm_server_url: data?.mineru_vlm_server_url ?? DEFAULT_PARSER_CONFIG.mineru_vlm_server_url ?? '',
      mineru_enable_formula: data?.mineru_enable_formula ?? DEFAULT_PARSER_CONFIG.mineru_enable_formula ?? true,
      mineru_enable_table: data?.mineru_enable_table ?? DEFAULT_PARSER_CONFIG.mineru_enable_table ?? true,
      mineru_parse_method: data?.mineru_parse_method ?? (data?.mineru_enable_ocr === false ? 'txt' : 'auto'),
      mineru_enable_ocr: data?.mineru_enable_ocr ?? DEFAULT_PARSER_CONFIG.mineru_enable_ocr ?? true,
      mineru_language: data?.mineru_language ?? DEFAULT_PARSER_CONFIG.mineru_language ?? 'ch',
      mineru_cloud_model: data?.mineru_cloud_model ?? DEFAULT_PARSER_CONFIG.mineru_cloud_model ?? '',
      mineru_cloud_enable_formula: data?.mineru_cloud_enable_formula ?? DEFAULT_PARSER_CONFIG.mineru_cloud_enable_formula ?? true,
      mineru_cloud_enable_table: data?.mineru_cloud_enable_table ?? DEFAULT_PARSER_CONFIG.mineru_cloud_enable_table ?? true,
      mineru_cloud_enable_ocr: data?.mineru_cloud_enable_ocr ?? DEFAULT_PARSER_CONFIG.mineru_cloud_enable_ocr ?? true,
      mineru_cloud_language: data?.mineru_cloud_language ?? DEFAULT_PARSER_CONFIG.mineru_cloud_language ?? 'ch',
      paddleocr_vl_endpoint: data?.paddleocr_vl_endpoint ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_endpoint ?? '',
      paddleocr_vl_use_seal_recognition: data?.paddleocr_vl_use_seal_recognition ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_use_seal_recognition ?? true,
      paddleocr_vl_use_chart_recognition: data?.paddleocr_vl_use_chart_recognition ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_use_chart_recognition ?? false,
      paddleocr_vl_cloud_token: data?.paddleocr_vl_cloud_token ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_cloud_token ?? '',
      paddleocr_vl_cloud_model: data?.paddleocr_vl_cloud_model ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_cloud_model ?? 'PaddleOCR-VL-1.6',
      paddleocr_vl_cloud_use_seal_recognition: data?.paddleocr_vl_cloud_use_seal_recognition ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_cloud_use_seal_recognition ?? true,
      paddleocr_vl_cloud_use_chart_recognition: data?.paddleocr_vl_cloud_use_chart_recognition ?? DEFAULT_PARSER_CONFIG.paddleocr_vl_cloud_use_chart_recognition ?? false,
    }
  } catch {
    config.value = { ...DEFAULT_PARSER_CONFIG }
  }
}

async function loadAll() {
  loading.value = true
  error.value = ''
  await Promise.all([loadEngines(), loadConfig(), checkWkcStatus()])
  loading.value = false
}

function buildConfigPayload(): ParserEngineConfig {
  return {
    docreader_addr: config.value.docreader_addr?.trim() ?? '',
    docreader_transport: (config.value.docreader_transport ?? 'grpc').trim() || 'grpc',
    mineru_endpoint: config.value.mineru_endpoint?.trim() ?? '',
    mineru_api_key: config.value.mineru_api_key?.trim() ?? '',
    mineru_server_api_key: config.value.mineru_server_api_key?.trim() ?? '',
    mineru_tier: config.value.mineru_tier?.trim() ?? '',
    mineru_model: config.value.mineru_model?.trim() ?? '',
    mineru_effort: config.value.mineru_effort ?? '',
    mineru_vlm_server_url: config.value.mineru_vlm_server_url?.trim() ?? '',
    mineru_enable_formula: config.value.mineru_enable_formula,
    mineru_enable_table: config.value.mineru_enable_table,
    mineru_parse_method: config.value.mineru_parse_method ?? 'auto',
    // Keep the legacy toggle during rolling upgrades. New servers prefer parse_method.
    mineru_enable_ocr: config.value.mineru_parse_method !== 'txt',
    mineru_language: config.value.mineru_language?.trim() ?? '',
    mineru_cloud_model: config.value.mineru_cloud_model?.trim() ?? '',
    mineru_cloud_enable_formula: config.value.mineru_cloud_enable_formula,
    mineru_cloud_enable_table: config.value.mineru_cloud_enable_table,
    mineru_cloud_enable_ocr: config.value.mineru_cloud_enable_ocr,
    mineru_cloud_language: config.value.mineru_cloud_language?.trim() ?? '',
    paddleocr_vl_endpoint: config.value.paddleocr_vl_endpoint?.trim() ?? '',
    paddleocr_vl_use_seal_recognition: config.value.paddleocr_vl_use_seal_recognition,
    paddleocr_vl_use_chart_recognition: config.value.paddleocr_vl_use_chart_recognition,
    paddleocr_vl_cloud_token: config.value.paddleocr_vl_cloud_token?.trim() ?? '',
    paddleocr_vl_cloud_model: config.value.paddleocr_vl_cloud_model?.trim() ?? '',
    paddleocr_vl_cloud_use_seal_recognition: config.value.paddleocr_vl_cloud_use_seal_recognition,
    paddleocr_vl_cloud_use_chart_recognition: config.value.paddleocr_vl_cloud_use_chart_recognition,
  }
}

async function onCheck() {
  if (!connected) {
    checkMessage.value = t('settings.parser.ensureDocreaderConnected')
    return
  }
  checking.value = true
  checkMessage.value = ''
  saveMessage.value = ''
  try {
    const res = await checkParserEngines(buildConfigPayload())
    engines.value = res?.data ?? []
    if (res?.connected !== undefined) {
      connected.value = res.connected
    }

    if (currentEngine.value) {
      if (currentEngine.value.Name === 'builtin') {
        if (connected.value) {
          checkMessage.value = t('settings.parser.checkSuccess', '测试连接成功')
          saveSuccess.value = true
        } else {
          checkMessage.value = t('settings.parser.checkFailed', '测试连接失败')
          saveSuccess.value = false
        }
      } else {
        const updatedEngine = engines.value.find(e => e.Name === currentEngine.value!.Name)
        if (updatedEngine) {
          if (updatedEngine.Available) {
            checkMessage.value = t('settings.parser.checkSuccess', '测试连接成功')
            saveSuccess.value = true
          } else {
            checkMessage.value = updatedEngine.UnavailableReason || t('settings.parser.checkFailed', '测试连接失败')
            saveSuccess.value = false
          }
        } else {
          checkMessage.value = t('settings.parser.checkFailed', '引擎状态未知')
          saveSuccess.value = false
        }
      }
    } else {
      checkMessage.value = t('settings.parser.checkDoneStatusUpdated', '检测已完成，状态已更新')
      saveSuccess.value = true
    }

    setTimeout(() => { checkMessage.value = '' }, 3000)
  } catch (e: any) {
    checkMessage.value = e?.message || t('settings.parser.checkFailed', '测试连接失败')
    saveSuccess.value = false
  } finally {
    checking.value = false
  }
}

async function onSave() {
  saving.value = true
  saveMessage.value = ''
  try {
    await updateParserEngineConfig(buildConfigPayload())
    saveSuccess.value = true
    saveMessage.value = t('settings.parser.saveSuccess')
    drawerVisible.value = false
    loadEngines()
  } catch (e: any) {
    saveSuccess.value = false
    saveMessage.value = e?.message || t('settings.parser.saveFailed')
  } finally {
    saving.value = false
  }
}

// ---- WeKnoraCloud 凭证状态 ----
const wkcState = ref<'loading' | 'unconfigured' | 'configured' | 'expired'>('loading')

async function checkWkcStatus() {
  wkcState.value = 'loading'
  try {
    const status = await getWeKnoraCloudStatus()
    if (status.needs_reinit) {
      wkcState.value = 'expired'
    } else if (status.has_models) {
      wkcState.value = 'configured'
    } else {
      wkcState.value = 'unconfigured'
    }
  } catch {
    wkcState.value = 'unconfigured'
  }
}

async function goToWkcSettings() {
  if (uiStore.showSettingsModal) {
    uiStore.closeSettings()
    await nextTick()
  }
  uiStore.openSettings('weknoracloud')
}

onMounted(loadAll)
</script>

<style lang="less" scoped>
@import (reference) '@/components/css/settings-section.less';

.parser-engine-settings {
  width: 100%;
}

.section-header {
  .settings-section-header();
}

.loading-state {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 48px 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-base);
}

.error-inline {
  padding: 16px 0;
}

.empty-state {
  padding: 48px 0;
  text-align: center;

  .empty-text {
    font-size: var(--app-text-base);
    color: var(--td-text-color-placeholder);
    margin: 0;
  }
}

// ---- 引擎分区 ----
.engine-section {
  margin-top: 24px;

  & + & {
    margin-top: 20px;
  }
}

.engine-section__title {
  margin: 0;
  font-size: var(--app-text-sm);
  font-weight: 600;
  line-height: 1.4;
  color: var(--td-text-color-secondary);
}

.engine-cards {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
  gap: 12px;
  margin-top: 12px;
}

// 次区标题即折叠开关：整行可点，带 caret 与数量角标。
.engine-section__toggle {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  padding: 0;
  border: 0;
  background: transparent;
  font: inherit;
  text-align: left;
  cursor: pointer;
  color: var(--td-text-color-secondary);

  &:hover .engine-section__title {
    color: var(--td-text-color-primary);
  }

  &:focus-visible {
    outline: 2px solid var(--td-brand-color);
    outline-offset: 2px;
    border-radius: var(--app-radius-xs);
  }
}

.engine-section__caret {
  font-size: var(--app-text-base);
  flex-shrink: 0;
  color: var(--td-text-color-placeholder);
}

.engine-section__count {
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 7px;
  font-size: var(--app-text-xs);
  font-weight: 500;
  line-height: 1;
  color: var(--td-text-color-placeholder);
  background: var(--td-bg-color-secondarycontainer);
  border-radius: var(--app-radius-lg);
}

// ---- 抽屉内容 — 与 ModelEditorDialog 同款约定 ----
// .form-item / .form-label / .form-desc / .weknoracloud-hint / .api-test
// 参照 frontend/src/components/ModelEditorDialog.vue 的命名与字号/间距
.form-item {
  margin-bottom: 0;
}

.form-label {
  display: block;
  margin-bottom: 6px;
  font-size: var(--app-text-md);
  font-weight: 500;
  color: var(--td-text-color-primary);
  line-height: 1.4;

  // 与 ModelEditorDialog 一致：必填星号前置
  &.required::before {
    content: '*';
    color: var(--td-error-color);
    margin-right: 4px;
    font-weight: 500;
    line-height: 1;
  }
}

.form-desc {
  margin: 4px 0 0 0;
  font-size: var(--app-text-sm);
  line-height: 1.5;
  color: var(--td-text-color-placeholder);
}

// 输入框统一字号
:deep(.t-input),
:deep(.t-select),
:deep(.t-textarea),
:deep(.t-input-number) {
  width: 100%;
  font-size: var(--app-text-md);
}

:deep(.t-checkbox) {
  font-size: var(--app-text-md);

  .t-checkbox__label {
    font-size: var(--app-text-md);
    color: var(--td-text-color-primary);
  }
}

// ---- DocReader 连接信息（builtin 引擎） ----
.docreader-block {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 14px;
  background: var(--td-bg-color-container-hover);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);

  .form-desc {
    margin-top: 0;
  }
}

.status-line {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.env-hint {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
  font-family: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, monospace;
}

// ---- 文件类型 chip ----
.file-types {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.file-type-chip {
  display: inline-flex;
  align-items: center;
  height: 22px;
  padding: 0 8px;
  font-size: var(--app-text-xs);
  font-weight: 500;
  color: var(--td-text-color-secondary);
  background: var(--td-bg-color-component);
  border-radius: var(--app-radius-xs);
  font-family: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, monospace;
  letter-spacing: 0.02em;
}

// ---- Inline alert（替代之前的 .weknoracloud-hint 卡片） ----
// 一行内表达 "状态信号 + 一句话 + 跳转 link"，无外框/无 3px 左边，
// 视觉重量与一行文字相当，section 内不会再被一个独立卡片打断。
.inline-alert {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: var(--app-text-md);
  line-height: 1.5;
  color: var(--td-text-color-secondary);
  flex-wrap: wrap;
}

.inline-alert__icon {
  font-size: var(--app-text-lg);
  flex-shrink: 0;
  color: var(--td-text-color-placeholder);
}

.inline-alert--ok .inline-alert__icon {
  color: var(--td-success-color);
}

.inline-alert--warn {
  color: var(--td-text-color-primary);

  .inline-alert__icon {
    color: var(--td-warning-color);
  }
}

.inline-alert__text {
  flex: 1 1 auto;
  min-width: 0;
}

// 行尾 link：跟普通 doc-link 一致的主题色，但更紧凑，行内排版
.inline-alert__action {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  font-size: var(--app-text-md);
  font-weight: 500;
  color: var(--td-brand-color);
  cursor: pointer;
  white-space: nowrap;
  transition: color var(--app-motion-fast) ease;

  &:hover {
    color: var(--td-brand-color-active);
  }

  .t-icon {
    font-size: var(--app-text-base);
  }
}

.spinning {
  animation: wk-spin 1s linear infinite;
}

// ---- 表单切换组（公式/表格/OCR） ----
.form-toggles {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  padding: 8px 0 0;
}

// ---- footer-left 测试连接消息（与 ModelEditorDialog 同款） ----
.footer-test-message {
  font-size: var(--app-text-sm);
  line-height: 1.4;
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;

  &.success {
    color: var(--td-brand-color-active);
  }

  &.error {
    color: var(--td-error-color);
  }
}

.status-icon {
  font-size: var(--app-text-xl);
  flex-shrink: 0;

  &.available {
    color: var(--td-brand-color);
  }

  &.unavailable {
    color: var(--td-error-color);
  }
}

// ---- 文档外链 ----
.doc-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: var(--app-text-md);
  font-weight: 500;
  color: var(--td-brand-color);
  text-decoration: none;
  transition: color var(--app-motion-fast) ease;

  &:hover {
    color: var(--td-brand-color-active);
  }

  .link-icon {
    font-size: var(--app-text-base);
  }

  // 副标题里的 inline 文档链接：与描述文字平铺一行，体量等同小字
  &--inline {
    margin-left: 6px;
    font-size: var(--app-text-sm);
    font-weight: 500;
    vertical-align: baseline;

    .link-icon {
      font-size: var(--app-text-sm);
    }
  }
}

</style>
