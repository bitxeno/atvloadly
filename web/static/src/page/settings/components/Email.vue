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
    <input
      v-model="modelValue.password"
      type="password"
      autocomplete="new-password"
      class="input input-bordered grow"
    />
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
</script>
