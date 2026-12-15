<script setup lang="ts">
defineProps<{ title: string; description?: string }>()
</script>

<template>
  <div class="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
    <div class="min-w-0 flex-1">
      <div class="flex items-center gap-2">
        <slot name="before" />
        <h1 class="page-title break-words">{{ title }}</h1>
        <slot name="after" />
      </div>
      <p v-if="description" class="text-muted-foreground mt-0.5">{{ description }}</p>
    </div>
    <div v-if="$slots.default" class="flex flex-wrap items-center gap-2 sm:shrink-0"><slot /></div>
  </div>
</template>
