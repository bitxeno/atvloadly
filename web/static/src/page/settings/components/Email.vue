<template>
  <div class="form-item">
    <label class="form-item-label">
      <span class="label-text">{{
        $t("settings.notification.email.smtp_host")
      }}</span>
    </label>
    <input
      v-model="modelValue.smtp_host"
      type="text"
      placeholder="smtp.example.com"
      class="input input-bordered grow"
    />
  </div>
  <div class="form-item">
    <label class="form-item-label">
      <span class="label-text">{{
        $t("settings.notification.email.smtp_port")
      }}</span>
    </label>
    <input
      v-model.number="modelValue.smtp_port"
      type="number"
      min="1"
      max="65535"
      placeholder="587"
      class="input input-bordered grow"
    />
  </div>
  <div class="form-item">
    <label class="form-item-label">
      <span class="label-text">{{
        $t("settings.notification.email.username")
      }}</span>
    </label>
    <input
      v-model="modelValue.username"
      type="text"
      autocomplete="off"
      class="input input-bordered grow"
    />
  </div>
  <div class="form-item">
    <label class="form-item-label">
      <span class="label-text">{{
        $t("settings.notification.email.password")
      }}</span>
    </label>
    <div class="join w-full atv-join-row">
      <input
        v-model="modelValue.password"
        type="password"
        :placeholder="modelValue.password_set ? $t('settings.notification.secret.configured_placeholder') : ''"
        autocomplete="new-password"
        class="input input-bordered join-item flex-1 min-w-0"
      />
      <button
        v-if="modelValue.password_set"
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
        $t("settings.notification.email.from")
      }}</span>
    </label>
    <input
      v-model="modelValue.from"
      type="email"
      placeholder="atvloadly@example.com"
      class="input input-bordered grow"
    />
  </div>
  <div class="form-item">
    <label class="form-item-label">
      <span class="label-text">{{
        $t("settings.notification.email.to")
      }}</span>
    </label>
    <input
      v-model="modelValue.to"
      type="text"
      placeholder="you@example.com"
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
  props.modelValue.password = "";
  props.modelValue.password_set = false;
}
</script>
