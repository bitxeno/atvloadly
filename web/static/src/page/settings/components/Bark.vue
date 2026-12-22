<template>
  <div class="form-item">
    <label class="form-item-label">
      <span class="label-text">Device Key</span>
    </label>
    <div class="join w-full atv-join-row">
      <input
        v-model="modelValue.device_key"
        type="text"
        :placeholder="modelValue.device_key_set ? $t('settings.notification.secret.configured_placeholder') : ''"
        autocomplete="off"
        class="input input-bordered join-item flex-1 min-w-0"
      />
      <button
        v-if="modelValue.device_key_set"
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
      <span class="label-text">Bark Server</span>
    </label>
    <input
      v-model="modelValue.bark_server"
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
  props.modelValue.device_key = "";
  props.modelValue.device_key_set = false;
}
</script>
