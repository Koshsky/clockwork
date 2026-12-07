<script setup lang="ts">
import { onBeforeUnmount, onMounted, watch } from 'vue'
import { useRoute } from 'vue-router'
import { closeHints, hintOpen, hintPageContent } from '@/composables/useHints'
import { SidePanel } from '../SidePanel'
import MarkdownView from '../MarkdownView/MarkdownView.vue'
import { t } from '../../../i18n'

defineOptions({ name: 'HintPanel' })

const route = useRoute()

// A hint belongs to the page it was opened on: navigating away closes it.
let stopRouteWatch: (() => void) | undefined
onMounted(() => {
  stopRouteWatch = watch(
    () => route.fullPath,
    () => closeHints(),
  )
})
onBeforeUnmount(() => stopRouteWatch?.())
</script>

<template>
  <SidePanel
    :open="hintOpen && !!hintPageContent"
    :title="hintPageContent?.title ?? ''"
    :close-label="t('ui.hint.close')"
    @close="closeHints"
  >
    <MarkdownView v-if="hintPageContent" :source="hintPageContent.body" />
  </SidePanel>
</template>
