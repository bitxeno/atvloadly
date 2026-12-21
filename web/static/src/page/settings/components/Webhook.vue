<template>
  <div class="form-item">
    <label class="form-item-label">
      <span class="label-text">{{ $t("settings.notification.webhook.url") }}</span>
    </label>
    <input
      v-model="modelValue.url"
      type="url"
      :placeholder="$t('settings.notification.webhook.url_placeholder')"
      class="input input-bordered grow"
    />
  </div>
  <div class="form-item">
    <label class="form-item-label">
      <span class="label-text">{{
        $t("settings.notification.webhook.method")
      }}</span>
    </label>
    <select v-model="modelValue.method" class="select select-bordered grow">
      <option value="GET">GET</option>
      <option value="POST">POST</option>
    </select>
  </div>
  <div v-show="modelValue.method == 'POST'" class="flex flex-col gap-y-4">
    <div class="form-item">
      <label class="form-item-label">
        <span class="label-text">{{
          $t("settings.notification.webhook.content_type")
        }}</span>
      </label>
      <select
        v-model="modelValue.content_type"
        class="select select-bordered grow"
      >
        <option value="text/plain">text/plain</option>
        <option value="application/json">application/json</option>
      </select>
    </div>
    <div class="form-item">
      <label class="form-item-label">
        <span class="label-text">{{
          $t("settings.notification.webhook.header")
        }}</span>
      </label>
      <div class="join w-full atv-join-row">
        <input
          v-model="modelValue.header"
          type="text"
          :placeholder="modelValue.header_set ? $t('settings.notification.secret.configured_placeholder') : $t('settings.notification.webhook.header_placeholder')"
          autocomplete="off"
          class="input input-bordered join-item flex-1 min-w-0"
        />
        <button
          v-if="modelValue.header_set"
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
        <span class="label-text">{{
          $t("settings.notification.webhook.body")
        }}</span>
      </label>
      <textarea
        v-model="modelValue.body"
        :placeholder="$t('settings.notification.webhook.body_placeholder')"
        class="textarea textarea-bordered grow"
        rows="4"
      ></textarea>
    </div>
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
  props.modelValue.header = "";
  props.modelValue.header_set = false;
}
</script>
