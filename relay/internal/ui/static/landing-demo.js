(() => {
  const button = document.querySelector('[data-wake-demo]');
  const log = document.querySelector('.wake-log');
  if (!button || !log) return;
  let reset;
  button.addEventListener('click', () => {
    clearTimeout(reset);
    log.classList.remove('is-playing');
    void log.offsetWidth;
    log.classList.add('is-playing');
    button.textContent = 'Demo: wake signal sent';
    reset = setTimeout(() => { button.textContent = '⏻ Wake home-server'; }, 1800);
  });
})();
