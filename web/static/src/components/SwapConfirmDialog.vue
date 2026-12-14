<template>
  <dialog :class="['modal', { 'modal-open': visible }]">
    <div class="modal-box atv-swap-dialog">
      <h3 class="font-bold text-lg">
        {{ $t("home.dialog.swap_confirm.title", { name: targetName, victim: victimName }) }}
      </h3>
      <p class="py-2 text-sm opacity-80">
        {{ $t("home.dialog.swap_confirm.warning", { victim: victimName }) }}
      </p>

      <div class="modal-action">
        <button class="btn" @click="close">
          {{ $t("home.dialog.delete_confirm.button.cancel") }}
        </button>
        <button class="btn btn-warning" @click="confirm">
          {{ $t("home.table.button.activate") }}
        </button>
      </div>
    </div>
  </dialog>
</template>

<script>
// SwapConfirmDialog confirms swapping another app out before an activation.
// The caller passes both app names so the user sees exactly which installed
// app will be backed up and uninstalled to free the signing slot; it only
// collects the choice and emits confirm/close, like DeactivateAppDialog.
export default {
  name: "SwapConfirmDialog",
  emits: ["confirm", "close"],
  data() {
    return {
      visible: false,
      targetName: "",
      victimName: "",
    };
  },
  methods: {
    show(targetName, victimName) {
      this.targetName = targetName || "";
      this.victimName = victimName || "";
      this.visible = true;
    },
    confirm() {
      this.visible = false;
      this.$emit("confirm");
    },
    close() {
      this.visible = false;
      this.$emit("close");
    },
  },
};
</script>

<style scoped>
.modal .modal-box.atv-swap-dialog {
  width: min(520px, calc(100vw - 24px));
  max-width: 520px;
}
</style>
