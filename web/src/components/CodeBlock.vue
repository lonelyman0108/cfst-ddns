<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Copy, Terminal } from '@lucide/vue'
import { copyText } from '@/utils/format'

const props = withDefaults(
  defineProps<{
    code: string
    /** 实际复制到剪贴板的文本；省略时复制 code */
    copyValue?: string
    label?: string
    copyTip?: string
    wrap?: boolean
  }>(),
  { wrap: true },
)

const { t } = useI18n()
const copied = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined

async function handleCopy() {
  const target = props.copyValue ?? props.code
  if (!target) return
  const ok = await copyText(target, props.copyTip)
  if (!ok) return
  copied.value = true
  clearTimeout(timer)
  timer = setTimeout(() => {
    copied.value = false
  }, 1600)
}

onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <div class="bg-muted/40 dark:bg-muted/25 relative overflow-hidden rounded-lg border">
    <div v-if="label" class="bg-muted/40 flex items-center justify-between gap-2 border-b px-3 py-1.5">
      <span class="text-muted-foreground flex min-w-0 items-center gap-1.5 text-xs font-medium">
        <Terminal class="size-3.5 shrink-0" />
        <span class="truncate">{{ label }}</span>
      </span>
      <button
        type="button"
        class="text-muted-foreground hover:text-foreground hover:bg-accent inline-flex shrink-0 items-center gap-1 rounded px-1.5 py-0.5 text-xs transition-colors"
        :aria-label="t('common.copy')"
        @click="handleCopy"
      >
        <Check v-if="copied" class="text-success size-3.5" />
        <Copy v-else class="size-3.5" />
        <span>{{ copied ? t('common.copied') : t('common.copy') }}</span>
      </button>
    </div>
    <button
      v-else
      type="button"
      class="bg-background/80 text-muted-foreground hover:text-foreground hover:bg-accent absolute top-2 right-2 inline-flex items-center gap-1 rounded-md border px-2 py-1 text-xs backdrop-blur-xs transition-colors"
      :aria-label="t('common.copy')"
      @click="handleCopy"
    >
      <Check v-if="copied" class="text-success size-3.5" />
      <Copy v-else class="size-3.5" />
      <span>{{ copied ? t('common.copied') : t('common.copy') }}</span>
    </button>
    <pre
      :class="[
        'text-code px-3 py-2.5 font-mono leading-relaxed',
        wrap ? 'break-all whitespace-pre-wrap' : 'overflow-x-auto whitespace-pre',
        !label && 'pr-28',
      ]"
    ><code>{{ code }}</code></pre>
  </div>
</template>
