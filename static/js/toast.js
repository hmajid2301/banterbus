document.addEventListener("alpine:init", () => {
  Alpine.data("toast", () => ({
    toasts: [],

    add(event) {
      // INFO: Don't stack duplicates: repeated identical messages (e.g. a
      // connection toast per websocket swap) refresh the existing toast
      // instead of piling up.
      const duplicate = this.toasts.find(
        (toast) => toast.message === event.detail.message && toast.type === event.detail.type,
      );
      if (duplicate) {
        const index = this.toasts.indexOf(duplicate);
        this.toasts.splice(index, 1, { ...duplicate, show: true });
        return;
      }

      this.toasts.push({
        id: `toast-${Math.random().toString(16).slice(2)}`,
        message: event.detail.message,
        type: event.detail.type,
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
      this.toasts.splice(index, 1, { ...toast, show: false });
      setTimeout(() => {
        const idx = this.toasts.findIndex((toast) => toast.id === id);
        if (idx !== -1) {
          this.toasts.splice(idx, 1);
        }
      }, 300);
    },

    dismiss(id) {
      let that = this;
      setTimeout(function () {
        that.remove(id);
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
      // leave
      setTimeout(function () {
        that.remove(id);
      }, 10000);
    },

    globalInit() {
      window.toast = function (message, type = "info") {
        window.dispatchEvent(
          new CustomEvent("add-toast", {
            detail: {
              message: message,
              type: type,
            },
          }),
        );
      };
    },
  }));
});
