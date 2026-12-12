<script setup lang="ts">
import { AtSign, Facebook, Github, Instagram, Mail, Music2 } from 'lucide-vue-next'
import type { AccountPlatform } from '../utils/accountIdentifiers'

defineProps<{ platform: AccountPlatform }>()
</script>

<template>
  <svg v-if="platform === 'x'" viewBox="0 0 24 24" fill="currentColor" class="h-4 w-4" aria-hidden="true">
    <path d="M18.9 1.15h3.68l-8.04 9.19L24 22.85h-7.4l-5.8-7.58-6.64 7.58H.47l8.6-9.83L0 1.15h7.6l5.24 6.93zM17.61 20.64h2.04L6.49 3.24H4.3z" />
  </svg>
  <Facebook v-else-if="platform === 'facebook'" class="h-4 w-4" :stroke-width="1.8" aria-hidden="true" />
  <Instagram v-else-if="platform === 'instagram'" class="h-4 w-4" :stroke-width="1.8" aria-hidden="true" />
  <Mail v-else-if="platform === 'gmail'" class="h-4 w-4" :stroke-width="1.8" aria-hidden="true" />
  <AtSign v-else-if="platform === 'threads'" class="h-4 w-4" :stroke-width="1.8" aria-hidden="true" />
  <Github v-else-if="platform === 'github'" class="h-4 w-4" :stroke-width="1.8" aria-hidden="true" />
  <span
    v-else-if="platform === 'reddit'"
    class="flex h-4 w-4 items-center justify-center rounded-full border border-current text-[8px] font-bold leading-none"
    aria-hidden="true"
  >r/</span>
  <Music2 v-else class="h-4 w-4" :stroke-width="1.8" aria-hidden="true" />
</template>
