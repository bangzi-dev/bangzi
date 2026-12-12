// Progressive enhancement for the language switcher: when JavaScript is
// available, choosing a language submits the form immediately. The manual
// button stays hidden — the template reveals it only without scripting —
// so this script is just the change listener.
document.querySelectorAll('select[data-switcher]').forEach(function (select) {
  select.addEventListener('change', function () {
    if (select.form) {
      select.form.submit();
    }
  });
});
