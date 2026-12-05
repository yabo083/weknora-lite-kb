<template>
  <button
    type="button"
    class="engine-card"
    :class="{ 'engine-card--active': active }"
    @click="$emit('select')"
  >
    <div class="engine-card__badge">
      <ParserEngineIcon :engine="engine.Name" />
    </div>
    <div class="engine-card__body">
      <div class="engine-card__header">
        <h3 class="engine-card__title">{{ name }}</h3>
        <span v-if="available" class="engine-card__status engine-card__status--on">
          <span class="engine-card__status-dot" />
          {{ $t('settings.parser.available') }}
        </span>
        <t-tooltip
          v-else-if="engine.UnavailableReason"
          :content="engine.UnavailableReason"
          placement="top"
        >
          <span class="engine-card__status engine-card__status--err engine-card__status--help">
            <span class="engine-card__status-dot" />
            {{ $t('settings.parser.unavailable') }}
          </span>
        </t-tooltip>
        <span v-else class="engine-card__status engine-card__status--err">
          <span class="engine-card__status-dot" />
          {{ $t('settings.parser.unavailable') }}
        </span>
      </div>
      <p class="engine-card__desc">{{ description }}</p>
      <div v-if="tags.length" class="engine-card__tags">
        <span v-for="tag in tags" :key="tag" class="engine-card__tag">{{ tag }}</span>
        <span v-if="remainingTags > 0" class="engine-card__tag engine-card__tag--more">
          {{ $t('settings.parser.moreFormats', { count: remainingTags }) }}
        </span>
      </div>
    </div>
  </button>
</template>

<script setup lang="ts">
import ParserEngineIcon from './ParserEngineIcon.vue'
import type { ParserEngineInfo } from '@/api/system'

withDefaults(
  defineProps<{
    engine: ParserEngineInfo
    name: string
    description: string
    available?: boolean
    active?: boolean
    tags?: string[]
    remainingTags?: number
  }>(),
  {
    available: false,
    active: false,
    tags: () => [],
    remainingTags: 0,
  },
)

defineEmits<{
  select: []
}>()
</script>

<style lang="less" scoped>
@import (reference) '@/components/css/provider-card.less';

// 与 ModelSettings / WebSearchSettings / McpSettings 同形的提供者卡片。
// 整张卡是一个 button —— 单击即打开配置抽屉；选中态用品牌色描边 + 极淡品牌底。
.engine-card {
  .provider-card();
  .provider-card-interactive();
  text-align: left;
  font: inherit;
  color: inherit;
  cursor: pointer;

  &--active {
    border-color: var(--td-brand-color);
    background: color-mix(in srgb, var(--td-brand-color) 4%, var(--td-bg-color-container));
    box-shadow: 0 4px 14px color-mix(in srgb, var(--td-brand-color) 12%, transparent);
  }
}

.engine-card__badge {
  .provider-card-badge();
  color: var(--td-text-color-secondary);
}

.engine-card__body {
  .provider-card-body();
}

.engine-card__header {
  .provider-card-header();
}

.engine-card__title {
  .provider-card-title();
}

// 与 McpSettings 一致的 dot+文字状态徽章。on=绿、err=红、help 用 cursor:help 提示。
.engine-card__status {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 1px 8px 1px 6px;
  font-size: var(--app-text-xs);
  font-weight: 500;
  line-height: 16px;
  border-radius: var(--app-radius-lg);
  background: var(--td-bg-color-secondarycontainer);

  &--on {
    color: var(--td-success-color-7);

    .engine-card__status-dot { background: var(--td-success-color); }
  }

  &--err {
    color: var(--td-error-color-7);

    .engine-card__status-dot { background: var(--td-error-color); }
  }

  &--help {
    cursor: help;
  }
}

.engine-card__status-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
}

.engine-card__desc {
  font-size: var(--app-text-sm);
  color: var(--td-text-color-secondary);
  margin: 0;
  line-height: 1.5;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

// 支持格式摘要：一行中性小 chip，多出的格式折叠成 "+N"。
.engine-card__tags {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  margin-top: 2px;
}

.engine-card__tag {
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 6px;
  font-size: var(--app-text-xs);
  font-weight: 500;
  line-height: 1;
  color: var(--td-text-color-placeholder);
  background: var(--td-bg-color-secondarycontainer);
  border-radius: var(--app-radius-xs);
  white-space: nowrap;

  &--more {
    color: var(--td-text-color-secondary);
  }
}
</style>
