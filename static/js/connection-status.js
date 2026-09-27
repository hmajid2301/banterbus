(function() {
  'use strict';

  let lastConnectionState = null;

  htmx.on('htmx:ws:after:connection', () => {
    if (lastConnectionState !== 'open') {
      window.toast('Connected', 'success');
      lastConnectionState = 'open';
    }
  });

  htmx.on('htmx:ws:close', () => {
    if (lastConnectionState !== 'closed') {
      window.toast('Disconnected - Reconnecting...', 'warning');
      lastConnectionState = 'closed';
    }
  });

  htmx.on('htmx:ws:before:connection', () => {
    if (lastConnectionState !== 'connecting') {
      window.toast('Connecting...', 'info');
      lastConnectionState = 'connecting';
    }
  });

  htmx.on('htmx:ws:error', () => {
    window.toast('Connection Error - Retrying...', 'failure');
    lastConnectionState = 'error';
  });

  // New screens are full-page OOB swaps, so jump back to the top.
  htmx.on('htmx:after:swap', (e) => {
    const source = e.detail && e.detail.ctx && e.detail.ctx.sourceElement;
    if (source && source.hasAttribute && source.hasAttribute('hx-ws:connect')) {
      window.scrollTo(0, 0);
    }
  });
})();
