document.addEventListener("alpine:init", () => {
  Alpine.data("toast", () => ({
    toasts: [],
    timers: {},

    add(event) {
      // Toasts sharing a key (e.g. connection status) replace each other;
      // unkeyed identical toasts share an implicit key so they don't stack.
      const key = event.detail.key ?? `${event.detail.type}|${event.detail.message}`;
      const existing = this.toasts.find((toast) => toast.key === key);
      if (existing) {
        const index = this.toasts.indexOf(existing);
        this.toasts.splice(index, 1, {
          ...existing,
          message: event.detail.message,
          type: event.detail.type,
          timeout: event.detail.timeout,
          show: true,
        });
        this.scheduleRemove(existing.id, event.detail.timeout);
        return;
      }

      this.toasts.push({
        id: `toast-${Math.random().toString(16).slice(2)}`,
        key: key,
        message: event.detail.message,
        type: event.detail.type,
        timeout: event.detail.timeout,
        show: false,
      });
    },

    show(id) {
      const toast = this.toasts.find((toast) => toast.id === id);
      const index = this.toasts.findIndex((toast) => toast.id === id);
      this.toasts.splice(index, 1, { ...toast, show: true });
    },

    remove(id) {
      const toast = this.toasts.find((toast) => toast.id === id);
      const index = this.toasts.findIndex((toast) => toast.id === id);
      if (index === -1) {
        return;
      }
      clearTimeout(this.timers[id]);
      this.toasts.splice(index, 1, { ...toast, show: false });
      // Keep exit removal restartable too: a keyed replacement revives this ID.
      this.timers[id] = setTimeout(() => {
        delete this.timers[id];
        const idx = this.toasts.findIndex((toast) => toast.id === id);
        if (idx !== -1) {
          this.toasts.splice(idx, 1);
        }
      }, 300);
    },

    dismiss(id) {
      clearTimeout(this.timers[id]);
      this.timers[id] = setTimeout(() => {
        delete this.timers[id];
        this.remove(id);
      }, 50);
    },

    copyToClipboard(message) {
      navigator.clipboard.writeText(message).then(() => {
        window.toast("Copied to clipboard", "success");
      }).catch(() => {
        window.toast("Failed to copy", "failure");
      });
    },

    toastInit(el) {
      const id = el.getAttribute("id");
      let that = this;
      // enter
      setTimeout(function () {
        that.show(id);
      }, 50);
      const toast = this.toasts.find((toast) => toast.id === id);
      this.scheduleRemove(id, toast && toast.timeout);
    },

    // Restartable auto-dismiss so a replaced toast gets its own full lifetime.
    scheduleRemove(id, timeout = 10000) {
      clearTimeout(this.timers[id]);
      this.timers[id] = setTimeout(() => {
        delete this.timers[id];
        this.remove(id);
      }, timeout || 10000);
    },

    globalInit() {
      window.toast = function (message, type = "info", options = {}) {
        window.dispatchEvent(
          new CustomEvent("add-toast", {
            detail: {
              message: message,
              type: type,
              key: options.key,
              timeout: options.timeout,
            },
          }),
        );
      };
    },
  }));
});
