<script setup lang="ts">
import { useModalFocus } from '@/composables/useModalFocus'
import { t } from '@/i18n'
import type { SidePanelProps } from './types'

const props = defineProps<SidePanelProps>()
const emit = defineEmits<{ close: [] }>()
const { dialogEl, onKeydown } = useModalFocus({
  open: () => props.open,
  onClose: () => emit('close'),
})
</script>

<template>
  <Teleport to="body">
    <Transition name="sp">
      <div v-if="open" class="sp-overlay" @mousedown.self="emit('close')">
        <div
          ref="dialogEl"
          class="sp-panel"
          :style="maxWidth ? { maxWidth } : undefined"
          role="dialog"
          aria-modal="true"
          :aria-label="title"
          tabindex="-1"
          @keydown="onKeydown"
        >
          <div class="sp-head">
            <h3 class="sp-title">{{ title }}</h3>
            <button type="button" class="sp-close" :aria-label="closeLabel ?? t('common.close')" @click="emit('close')">✕</button>
          </div>
          <div class="sp-body">
            <slot />
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
@import "../../../styles/tokens.css";
.sp-overlay {
  position: fixed;
  inset: 0;
  z-index: var(--z-side-dialog);
  display: flex;
  justify-content: flex-end;
  background: rgba(0, 0, 0, 0.4);
}
.sp-panel {
  width: 96vw;
  max-width: 660px;
  height: 100%;
  background: var(--ui-surface);
  color: var(--ui-text);
  box-shadow: var(--ui-shadow-md);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  transition: transform 0.22s ease-out, opacity 0.22s ease-out;
}
.sp-enter-active,
.sp-leave-active {
  transition: opacity 0.22s ease-out;
}
.sp-enter-from,
.sp-leave-to {
  opacity: 0;
}
.sp-enter-from .sp-panel,
.sp-leave-to .sp-panel {
  transform: translateX(24px);
  opacity: 0;
}
@media (prefers-reduced-motion: reduce) {
  .sp-enter-active,
  .sp-leave-active,
  .sp-panel {
    transition: none;
  }
}
.sp-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 14px 16px;
  border-bottom: 1px solid var(--ui-border);
  flex-shrink: 0;
}
.sp-title {
  margin: 0;
  font-size: calc(var(--ui-font-scale, 1) * 19px);
  font-weight: 700;
  overflow-wrap: anywhere;
}
.sp-close {
  border: none;
  background: transparent;
  font-size: calc(var(--ui-font-scale, 1) * 14px);
  line-height: 1;
  color: var(--ui-text-muted);
  cursor: pointer;
  padding: 4px 8px;
  border-radius: 6px;
}
.sp-close:hover {
  background: var(--ui-surface-2);
  color: var(--ui-text);
}
.sp-body {
  flex: 1;
  overflow-y: auto;
  padding: 14px 16px;
}
</style>
