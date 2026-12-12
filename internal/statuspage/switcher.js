// Progressive enhancement for the language switcher: when JavaScript is
// available, choosing a language submits the form immediately and the
// manual Switch button is hidden. Without JavaScript the button stays
// and the form still submits as a plain GET.
document.documentElement.classList.add('js');
document.querySelectorAll('select[data-switcher]').forEach(function (select) {
  select.addEventListener('change', function () {
    if (select.form) {
      select.form.submit();
    }
  });
});
