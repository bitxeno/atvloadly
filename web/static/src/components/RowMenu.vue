<template>
  <div
    ref="root"
    class="atv-row-menu-anchor"
    @mouseenter="onPointerEnter"
    @mouseleave="onPointerLeave"
    @focusin="open"
    @focusout="onFocusOut"
    @keydown.esc.stop="onEscape"
    @click="open"
  >
    <slot></slot>

    <Transition name="atv-row-menu">
      <!-- The menu is fixed positioned while open. That takes it out of the
           table's scroll container, so neither the hidden menu nor the open
           one adds vertical overflow, and the table keeps its horizontal
           scroll. -->
      <div
        v-show="isOpen"
        ref="menu"
        class="atv-row-menu"
        :style="menuStyle"
      >
        <slot name="menu"></slot>
      </div>
    </Transition>
  </div>
</template>

<script>
import {
  autoUpdate,
  computePosition,
  flip,
  offset,
  shift,
} from "@floating-ui/dom";

// Hover-out grace: a fixed menu can sit a few pixels away from its trigger
// after flip/shift, so give the pointer time to cross into it.
const CLOSE_DELAY = 120;

export default {
  name: "RowMenu",
  emits: ["close", "leave"],
  data() {
    return {
      isOpen: false,
      positioned: false,
      x: 0,
      y: 0,
      transformOrigin: "top right",
      closeTimer: null,
      stopTracking: null,
      // Escape closes the menu and returns focus to the trigger. That focus
      // must not immediately reopen it through the focusin handler.
      suppressFocusOpen: false,
    };
  },
  computed: {
    menuStyle() {
      return {
        left: `${this.x}px`,
        top: `${this.y}px`,
        transformOrigin: this.transformOrigin,
        // Measure the menu before the first paint so it never flashes at 0,0.
        visibility: this.positioned ? "visible" : "hidden",
      };
    },
  },
  beforeUnmount() {
    this.cancelScheduledClose();
    this.stopAutoUpdate();
    document.removeEventListener("pointerdown", this.onDocumentPointerDown, true);
  },
  methods: {
    open() {
      if (this.suppressFocusOpen) return;
      this.cancelScheduledClose();
      if (this.isOpen) return;

      this.isOpen = true;
      this.positioned = false;
      document.addEventListener("pointerdown", this.onDocumentPointerDown, true);

      this.$nextTick(() => {
        if (!this.isOpen) return;
        this.startAutoUpdate();
      });
    },
    close() {
      if (!this.isOpen) return;

      this.cancelScheduledClose();
      this.isOpen = false;
      this.$emit("close");
      this.stopAutoUpdate();
      document.removeEventListener("pointerdown", this.onDocumentPointerDown, true);
    },
    onPointerEnter() {
      this.cancelScheduledClose();
      this.open();
    },
    onPointerLeave() {
      this.$emit("leave");
      this.scheduleClose();
    },
    onFocusOut(event) {
      // Focus moving between the trigger and the menu items stays inside the
      // component. Anything else closes the menu.
      if (this.$refs.root && this.$refs.root.contains(event.relatedTarget)) return;
      this.scheduleClose();
    },
    onEscape() {
      if (!this.isOpen) return;
      this.suppressFocusOpen = true;
      this.close();
      this.focusTrigger();
      this.$nextTick(() => {
        this.suppressFocusOpen = false;
      });
    },
    onDocumentPointerDown(event) {
      if (this.$refs.root && this.$refs.root.contains(event.target)) return;
      this.close();
    },
    scheduleClose() {
      this.cancelScheduledClose();
      this.closeTimer = setTimeout(() => {
        this.closeTimer = null;
        // A click keeps the menu open through focus, like daisyUI's
        // :focus-within rule. The pointer may also have returned while the
        // timer was pending.
        if (this.isFocusInside() || this.isPointerInside()) return;
        this.close();
      }, CLOSE_DELAY);
    },
    cancelScheduledClose() {
      if (this.closeTimer === null) return;
      clearTimeout(this.closeTimer);
      this.closeTimer = null;
    },
    isFocusInside() {
      const active = document.activeElement;
      return !!active && !!this.$refs.root && this.$refs.root.contains(active);
    },
    isPointerInside() {
      return !!this.$refs.root && this.$refs.root.matches(":hover");
    },
    focusTrigger() {
      const trigger = this.$refs.root && this.$refs.root.querySelector('[tabindex="0"]');
      if (trigger) trigger.focus();
    },
    startAutoUpdate() {
      this.stopAutoUpdate();
      const root = this.$refs.root;
      const menu = this.$refs.menu;
      if (!root || !menu) return;
      this.stopTracking = autoUpdate(root, menu, this.updatePosition);
    },
    stopAutoUpdate() {
      if (this.stopTracking) {
        this.stopTracking();
        this.stopTracking = null;
      }
    },
    async updatePosition() {
      const root = this.$refs.root;
      const menu = this.$refs.menu;
      if (!root || !menu) return;

      const { x, y, placement } = await computePosition(root, menu, {
        placement: "bottom-end",
        strategy: "fixed",
        middleware: [
          offset(0),
          flip({ padding: 8, fallbackPlacements: ["top-end"] }),
          shift({ padding: 8 }),
        ],
      });
      if (!this.isOpen) return;

      this.x = x;
      this.y = y;
      this.transformOrigin = placement === "top-end" ? "bottom right" : "top right";
      this.positioned = true;
    },
  },
};
</script>

<style lang="postcss" scoped>
.atv-row-menu-anchor {
  position: relative;
  display: inline-block;
}

.atv-row-menu {
  position: fixed;
  z-index: 10;
}

.atv-row-menu-enter-active,
.atv-row-menu-leave-active {
  transition:
    opacity 200ms cubic-bezier(0, 0, 0.2, 1),
    transform 200ms cubic-bezier(0, 0, 0.2, 1);
}

.atv-row-menu-enter-from,
.atv-row-menu-leave-to {
  opacity: 0;
  transform: scale(0.95);
}
</style>
