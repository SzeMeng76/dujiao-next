<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Copy } from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { copyText } from '@/utils/clipboard'
import { notifySuccess } from '@/utils/notify'
import {
  CARD_SECRET_FORMAT_SAMPLE,
  CardSecretFormatError,
  formatSecretText,
  type CardSecretFormatErrorCode,
  type FormattedSecretText,
} from '@/utils/cardSecretFormatter'

const props = defineProps<{
  modelValue: boolean
  initialText?: string
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  apply: [text: string]
  applyAndImport: [text: string]
}>()

const { t } = useI18n()

const sourceText = ref('')
const delimiter = ref('auto')
const customDelimiter = ref('----')
const template = ref('')
const trimCols = ref(true)
const dedupCols = ref(true)
const stripLineNumbers = ref(true)
const dropTrailingEmpty = ref(true)
const copied = ref(false)

watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      sourceText.value = props.initialText ?? ''
      copied.value = false
    }
  },
)

const close = (value: boolean) => emit('update:modelValue', value)

const effectiveDelimiter = computed(() => {
  if (delimiter.value === 'custom') return customDelimiter.value || '----'
  if (delimiter.value === 'tab') return '\t'
  return delimiter.value
})

type ResultState =
  | { ok: true; data: FormattedSecretText }
  | { ok: false; code: CardSecretFormatErrorCode }

const result = computed<ResultState>(() => {
  try {
    return {
      ok: true,
      data: formatSecretText(sourceText.value, {
        delimiter: effectiveDelimiter.value,
        template: template.value,
        trim: trimCols.value,
        dedup: dedupCols.value,
        stripLineNumbers: stripLineNumbers.value,
        dropTrailingEmptyColumns: dropTrailingEmpty.value,
      }),
    }
  } catch (err) {
    if (err instanceof CardSecretFormatError) return { ok: false, code: err.code }
    throw err
  }
})

const errorText = computed(() => {
  if (result.value.ok) return ''
  const keys: Record<CardSecretFormatErrorCode, string> = {
    'too-large': 'admin.cardSecrets.formatAssistant.tooLarge',
    'too-many-lines': 'admin.cardSecrets.formatAssistant.tooManyLines',
    'template-too-long': 'admin.cardSecrets.formatAssistant.templateTooLong',
  }
  return t(keys[result.value.code])
})

const outputText = computed(() => (result.value.ok ? result.value.data.text : ''))
const canUseResult = computed(() => result.value.ok && outputText.value.length > 0)
const previewColumns = computed(() =>
  result.value.ok ? Array.from({ length: Math.min(result.value.data.maxCols, 10) }, (_, i) => i + 1) : [],
)
const previewRows = computed(() => (result.value.ok ? result.value.data.rows.slice(0, 8) : []))

const delimiterLabel = computed(() => {
  if (!result.value.ok) return '----'
  return result.value.data.delimiter === '\t' ? 'Tab' : result.value.data.delimiter
})

const presets = computed(() => [
  { label: t('admin.cardSecrets.formatAssistant.presetAccountPassword'), value: '{1}:{2}' },
  { label: t('admin.cardSecrets.formatAssistant.presetAccountPassword2fa'), value: '{1}:{2}:{3}' },
  { label: t('admin.cardSecrets.formatAssistant.presetFirstColumn'), value: '{1}' },
  { label: t('admin.cardSecrets.formatAssistant.presetSecondColumn'), value: '{2}' },
  { label: t('admin.cardSecrets.formatAssistant.presetThirdColumn'), value: '{3}' },
])

const loadSample = () => {
  sourceText.value = CARD_SECRET_FORMAT_SAMPLE
}

const clearSource = () => {
  sourceText.value = ''
}

const copyResult = async () => {
  if (!canUseResult.value) return
  await copyText(outputText.value)
  notifySuccess(t('admin.cardSecrets.formatAssistant.copied'))
  copied.value = true
  window.setTimeout(() => {
    copied.value = false
  }, 1500)
}

const applyResult = () => {
  if (!canUseResult.value) return
  emit('apply', outputText.value)
  close(false)
}

const applyAndImport = () => {
  if (!canUseResult.value) return
  emit('applyAndImport', outputText.value)
  close(false)
}
</script>

<template>
  <Dialog :open="modelValue" @update:open="close">
    <DialogContent class="max-h-[90vh] w-[calc(100vw-1rem)] max-w-3xl overflow-y-auto p-4 sm:p-6">
      <DialogHeader>
        <DialogTitle>{{ t('admin.cardSecrets.formatAssistant.title') }}</DialogTitle>
        <DialogDescription>{{ t('admin.cardSecrets.formatAssistant.description') }}</DialogDescription>
      </DialogHeader>

      <div class="grid min-w-0 gap-4 [&>*]:min-w-0">
        <div>
          <div class="mb-1.5 flex items-center justify-between gap-2">
            <label class="text-xs font-medium text-muted-foreground">
              {{ t('admin.cardSecrets.formatAssistant.sourceLabel') }}
            </label>
            <div class="flex items-center gap-1">
              <Button type="button" size="sm" variant="ghost" @click="loadSample">
                {{ t('admin.cardSecrets.formatAssistant.sample') }}
              </Button>
              <Button type="button" size="sm" variant="ghost" @click="clearSource">
                {{ t('admin.cardSecrets.formatAssistant.clear') }}
              </Button>
            </div>
          </div>
          <Textarea
            v-model="sourceText"
            rows="6"
            class="font-mono text-xs"
            :placeholder="t('admin.cardSecrets.formatAssistant.sourcePlaceholder')"
          />
        </div>

        <div class="grid gap-4 sm:grid-cols-2">
          <div>
            <label class="mb-1.5 block text-xs font-medium text-muted-foreground">
              {{ t('admin.cardSecrets.formatAssistant.delimiterLabel') }}
            </label>
            <Select v-model="delimiter">
              <SelectTrigger class="h-10 w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="auto">{{ t('admin.cardSecrets.formatAssistant.delimiterAuto') }}</SelectItem>
                <SelectItem value="----">----</SelectItem>
                <SelectItem value="|">|</SelectItem>
                <SelectItem value="tab">{{ t('admin.cardSecrets.formatAssistant.delimiterTab') }}</SelectItem>
                <SelectItem value=":">:</SelectItem>
                <SelectItem value=",">,</SelectItem>
                <SelectItem value=";">;</SelectItem>
                <SelectItem value="custom">{{ t('admin.cardSecrets.formatAssistant.delimiterCustom') }}</SelectItem>
              </SelectContent>
            </Select>
            <Input
              v-if="delimiter === 'custom'"
              v-model="customDelimiter"
              class="mt-2 font-mono"
              :placeholder="t('admin.cardSecrets.formatAssistant.customDelimiterPlaceholder')"
            />
          </div>

          <div>
            <label class="mb-1.5 block text-xs font-medium text-muted-foreground">
              {{ t('admin.cardSecrets.formatAssistant.templateLabel') }}
            </label>
            <Input
              v-model="template"
              class="h-10 font-mono"
              :placeholder="t('admin.cardSecrets.formatAssistant.templatePlaceholder')"
            />
            <p class="mt-1.5 text-xs text-muted-foreground">
              {{ t('admin.cardSecrets.formatAssistant.templateHintPrefix') }}
              <code>{1}</code> <code>{2}</code> <code>{3}</code>
              {{ t('admin.cardSecrets.formatAssistant.templateHintSuffix') }}
            </p>
            <p class="mt-1 text-xs text-muted-foreground">
              {{ t('admin.cardSecrets.formatAssistant.templateSeparatorHint') }}
            </p>
          </div>
        </div>

        <div class="flex min-w-0 max-w-full flex-wrap gap-1.5">
          <Button
            v-for="preset in presets"
            :key="preset.value"
            type="button"
            size="sm"
            variant="outline"
            @click="template = preset.value"
          >
            {{ preset.label }}
          </Button>
        </div>

        <div class="flex flex-wrap items-center gap-6">
          <label class="flex cursor-pointer items-center gap-2 text-sm text-foreground">
            <Checkbox v-model="trimCols" />
            <span>{{ t('admin.cardSecrets.formatAssistant.trimLabel') }}</span>
          </label>
          <label class="flex cursor-pointer items-center gap-2 text-sm text-foreground">
            <Checkbox v-model="dedupCols" />
            <span>{{ t('admin.cardSecrets.formatAssistant.dedupLabel') }}</span>
          </label>
          <label class="flex cursor-pointer items-center gap-2 text-sm text-foreground">
            <Checkbox v-model="stripLineNumbers" />
            <span>{{ t('admin.cardSecrets.formatAssistant.stripLineNumbersLabel') }}</span>
          </label>
          <label class="flex cursor-pointer items-center gap-2 text-sm text-foreground">
            <Checkbox v-model="dropTrailingEmpty" />
            <span>{{ t('admin.cardSecrets.formatAssistant.dropTrailingEmptyLabel') }}</span>
          </label>
        </div>

        <div v-if="errorText" class="rounded-lg border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive">
          {{ errorText }}
        </div>

        <div>
          <div class="mb-1.5 flex flex-wrap items-center gap-2">
            <label class="text-xs font-medium text-muted-foreground">
              {{ t('admin.cardSecrets.formatAssistant.resultLabel') }}
            </label>
            <template v-if="result.ok">
              <Badge variant="outline">
                {{ t('admin.cardSecrets.formatAssistant.detectedDelimiter', { delimiter: delimiterLabel }) }}
              </Badge>
              <Badge variant="secondary">
                {{ t('admin.cardSecrets.formatAssistant.validRows', { count: result.data.lines.length }) }}
              </Badge>
              <Badge variant="outline">
                {{ t('admin.cardSecrets.formatAssistant.maxColumns', { count: result.data.maxCols }) }}
              </Badge>
              <Badge :variant="result.data.dupCount > 0 ? 'secondary' : 'outline'">
                {{ t('admin.cardSecrets.formatAssistant.dedupedRows', { count: result.data.dupCount }) }}
              </Badge>
            </template>
          </div>
          <Textarea
            :model-value="outputText"
            rows="6"
            readonly
            class="font-mono text-xs"
            :placeholder="t('admin.cardSecrets.formatAssistant.resultPlaceholder')"
          />
        </div>

        <div v-if="previewRows.length">
          <p class="mb-1.5 text-xs font-medium text-muted-foreground">
            {{ t('admin.cardSecrets.formatAssistant.previewTitle') }}
          </p>
          <div class="overflow-x-auto rounded-lg border border-border">
            <table class="w-full text-left text-xs">
              <thead class="border-b border-border bg-muted/50">
                <tr>
                  <th v-for="col in previewColumns" :key="col" class="px-2 py-1.5 font-medium text-muted-foreground">
                    { {{ col }} }
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(row, rowIdx) in previewRows" :key="rowIdx" class="border-b border-border last:border-b-0">
                  <td
                    v-for="col in previewColumns"
                    :key="col"
                    class="max-w-[180px] truncate px-2 py-1.5 font-mono"
                    :title="row[col - 1] || ''"
                  >
                    {{ row[col - 1] || '' }}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <DialogFooter class="sticky bottom-0 -mb-1 bg-background pb-1 pt-3">
        <Button type="button" variant="outline" @click="close(false)">
          {{ t('admin.cardSecrets.formatAssistant.cancel') }}
        </Button>
        <Button type="button" variant="outline" :disabled="!canUseResult" @click="copyResult">
          <Check v-if="copied" class="mr-1.5 h-3.5 w-3.5" />
          <Copy v-else class="mr-1.5 h-3.5 w-3.5" />
          {{ t('admin.cardSecrets.formatAssistant.copyResult') }}
        </Button>
        <Button type="button" variant="outline" :disabled="!canUseResult" @click="applyResult">
          {{ t('admin.cardSecrets.formatAssistant.applyToBatch') }}
        </Button>
        <Button type="button" :disabled="!canUseResult" @click="applyAndImport">
          {{ t('admin.cardSecrets.formatAssistant.applyAndImport') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
