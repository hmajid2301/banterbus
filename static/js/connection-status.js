(function() {
  'use strict';

  let lastConnectionState = null;
  let gameScreenSwapping = false;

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

  // New screens are full-page OOB swaps, so jump back to the top. Only do this
  // when #page itself changes; in-place updates such as live vote tallies must
  // not yank the viewport.
  htmx.on('htmx:before:swap', (e) => {
    const tasks = e.detail && e.detail.tasks;
    gameScreenSwapping = Array.isArray(tasks) && tasks.some((task) => {
      const target = task && task.target;
      return target && target.id === 'page';
    });
  });

  htmx.on('htmx:after:swap', () => {
    if (gameScreenSwapping) {
      gameScreenSwapping = false;
      window.scrollTo(0, 0);
    }
  });
})();
