<template>
  <dialog :class="['modal', { 'modal-open': visible }]">
    <div class="modal-box atv-deactivate-dialog">
      <h3 class="font-bold text-lg">{{ $t("home.dialog.deactivate_confirm.title", { name: name }) }}</h3>
      <p class="py-2 text-sm opacity-80">{{ $t("home.dialog.deactivate_confirm.warning") }}</p>

      <div class="modal-action">
        <button class="btn" @click="close">
          {{ $t("home.dialog.delete_confirm.button.cancel") }}
        </button>
        <button class="btn btn-warning" @click="confirm">
          {{ $t("home.table.button.deactivate") }}
        </button>
      </div>
    </div>
  </dialog>
</template>

<script>
// DeactivateAppDialog confirms removing an app's provisioning profiles. It only
// collects the choice; the caller runs the deactivation after confirm, so the
// user reads what deactivation does before anything happens.
export default {
  name: "DeactivateAppDialog",
  emits: ["confirm", "close"],
  data() {
    return {
      visible: false,
      name: "",
    };
  },
  methods: {
    show(name) {
      this.name = name || "";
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
.modal .modal-box.atv-deactivate-dialog {
  width: min(520px, calc(100vw - 24px));
  max-width: 520px;
}
</style>
