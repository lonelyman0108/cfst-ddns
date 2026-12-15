<script setup lang="ts">
import type { HTMLAttributes } from "vue"
import { cn } from "@/lib/utils"

const props = defineProps<{
  class?: HTMLAttributes["class"]
}>()
</script>

<template>
  <div
    data-slot="card-header"
    :class="cn('@container/card-header grid grid-cols-1 auto-rows-min grid-rows-[auto_auto] items-start gap-x-3 gap-0.5 px-4 sm:px-5 has-data-[slot=card-action]:grid-cols-[minmax(0,1fr)_auto] [.border-b]:pb-3', props.class)"
  >
    <slot />
  </div>
</template>
