<template>
  <div class="form-item">
    <label class="form-item-label">
      <span class="label-text">BotToken</span>
    </label>
    <div class="join w-full atv-join-row">
      <input
        v-model="modelValue.bot_token"
        type="text"
        :placeholder="modelValue.bot_token_set ? $t('settings.notification.secret.configured_placeholder') : ''"
        autocomplete="off"
        class="input input-bordered join-item flex-1 min-w-0"
      />
      <button
        v-if="modelValue.bot_token_set"
        type="button"
        class="btn btn-primary join-item"
        :title="$t('settings.notification.secret.clear')"
        :aria-label="$t('settings.notification.secret.clear')"
        @click="clearSecret"
      >×</button>
    </div>
  </div>
  <div class="form-item">
    <label class="form-item-label">
      <span class="label-text">ChatID</span>
    </label>
    <input
      v-model="modelValue.chat_id"
      type="text"
      placeholder=""
      class="input input-bordered grow"
    />
  </div>
</template>

<script setup>
const props = defineProps({
  modelValue: {
    type: Object,
    required: true,
  },
});

function clearSecret() {
  props.modelValue.bot_token = "";
  props.modelValue.bot_token_set = false;
}
</script>
