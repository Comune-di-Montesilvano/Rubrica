// Rubrica remota: focus sull'esito della ricerca (lo screen reader lo
// annuncia subito) ed Esc nel campo per svuotarlo. Senza JS la pagina
// funziona comunque.
document.addEventListener("DOMContentLoaded", function () {
  var esito = document.getElementById("esito");
  if (esito) {
    esito.focus();
  }
  var q = document.getElementById("q");
  if (q) {
    q.addEventListener("keydown", function (e) {
      if (e.key === "Escape") {
        e.preventDefault();
        q.value = "";
        q.focus();
      }
    });
  }
});
