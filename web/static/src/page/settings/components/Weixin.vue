<template>
  <div class="form-item">
    <label class="form-item-label">
      <span class="label-text">{{
        $t("settings.notification.weixin.corp_id")
      }}</span>
    </label>
    <input
      v-model="modelValue.corp_id"
      type="text"
      placeholder=""
      class="input input-bordered grow"
    />
  </div>
  <div class="form-item">
    <label class="form-item-label">
      <span class="label-text">{{
        $t("settings.notification.weixin.corp_secret")
      }}</span>
    </label>
    <div class="join w-full atv-join-row">
      <input
        v-model="modelValue.corp_secret"
        type="text"
        :placeholder="modelValue.corp_secret_set ? $t('settings.notification.secret.configured_placeholder') : ''"
        autocomplete="off"
        class="input input-bordered join-item flex-1 min-w-0"
      />
      <button
        v-if="modelValue.corp_secret_set"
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
        $t("settings.notification.weixin.agent_id")
      }}</span>
    </label>
    <input
      v-model="modelValue.agent_id"
      type="text"
      placeholder=""
      class="input input-bordered grow"
    />
  </div>
  <div class="form-item">
    <label class="form-item-label">
      <span class="label-text">{{
        $t("settings.notification.weixin.touser")
      }}</span>
    </label>
    <input
      v-model="modelValue.to_user"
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
  props.modelValue.corp_secret = "";
  props.modelValue.corp_secret_set = false;
}
</script>
