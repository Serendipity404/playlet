<script setup lang="ts">
import { Eye, EyeOff } from 'lucide-vue-next'
import { isFamily } from '../services/core'
import { useVisualPrivacy } from '../services/visualPrivacy'

const privacy = useVisualPrivacy()
</script>

<template>
  <button v-if="privacy && !isFamily" class="pl-icon" type="button" aria-label="限制级画面模糊"
    :title="privacy.enabled.value ? '限制级画面模糊已开启' : '限制级画面模糊已关闭'"
    :aria-pressed="privacy.enabled.value" :disabled="privacy.pending.value" @click="privacy.toggle()">
    <Eye v-if="privacy.enabled.value" :size="20" aria-hidden="true" />
    <EyeOff v-else :size="20" aria-hidden="true" />
  </button>
</template>
