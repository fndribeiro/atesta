// Atesta: comportamento mínimo, sem dependências. A página funciona sem JS;
// isto só tira cliques: máscara do documento, áudio, troca automática do
// captcha perto de expirar e bloqueio de envio duplo.
(function () {
  "use strict";

  function mascararDocumento(valor) {
    var v = valor.toUpperCase().replace(/[^0-9A-Z]/g, "").slice(0, 14);
    if (v.length <= 11 && /^[0-9]*$/.test(v)) {
      return v.replace(/^(\d{3})(\d)/, "$1.$2").replace(/^(\d{3})\.(\d{3})(\d)/, "$1.$2.$3").replace(/\.(\d{3})(\d)/, ".$1-$2");
    }
    return v.replace(/^(\w{2})(\w)/, "$1.$2").replace(/^(\w{2})\.(\w{3})(\w)/, "$1.$2.$3")
      .replace(/^(\w{2})\.(\w{3})\.(\w{3})(\w)/, "$1.$2.$3/$4").replace(/\/(\w{4})(\w)/, "/$1-$2");
  }

  document.querySelectorAll("[data-mascara-documento]").forEach(function (campo) {
    campo.addEventListener("input", function () { campo.value = mascararDocumento(campo.value); });
  });

  // O token do captcha do TST vale 60 s: troca a imagem se estiver perto de expirar.
  var MARGEM_MS = 20000;

  function trocarCaptcha(bloco, comAudio) {
    var codigo = bloco.getAttribute("data-desafio");
    var url = "/desafios/" + encodeURIComponent(codigo) + (comAudio ? "?audio" : "");
    return fetch(url, { headers: { Accept: "application/json" }, credentials: "same-origin" })
      .then(function (r) { if (!r.ok) { throw new Error("captcha indisponível"); } return r.json(); })
      .then(function (d) {
        bloco.querySelector("img.captcha").src = d.imagem;
        bloco.querySelector("input[type=hidden]").value = d.token;
        bloco.setAttribute("data-expira", d.expiraEm);
        var audio = bloco.querySelector("audio");
        if (audio && d.audio) { audio.src = d.audio; audio.hidden = false; }
        var campo = bloco.querySelector("input[name^=resposta-]");
        campo.value = "";
        campo.focus();
      })
      .catch(function () { /* mantém a imagem atual; o envio mostrará o erro */ });
  }

  function expirando(bloco) {
    return Number(bloco.getAttribute("data-expira")) - Date.now() < MARGEM_MS;
  }

  document.querySelectorAll("[data-desafio]").forEach(function (bloco) {
    var trocar = bloco.querySelector("[data-trocar]");
    if (trocar) { trocar.addEventListener("click", function () { trocarCaptcha(bloco); }); }
    var ouvir = bloco.querySelector("[data-ouvir]");
    if (ouvir) {
      // O áudio pesa ~470 KB: só é baixado aqui, junto com um captcha novo.
      ouvir.addEventListener("click", function () {
        trocarCaptcha(bloco, true).then(function () {
          var audio = bloco.querySelector("audio");
          if (audio && audio.src) { audio.play().catch(function () { /* o usuário toca no player */ }); }
        });
      });
    }
    var campo = bloco.querySelector("input[name^=resposta-]");
    campo.addEventListener("focus", function () { if (expirando(bloco) && campo.value === "") { trocarCaptcha(bloco); } });
  });

  document.querySelectorAll("form[data-enviando]").forEach(function (form) {
    form.addEventListener("submit", function () {
      var botao = form.querySelector("button[type=submit]");
      botao.disabled = true;
      botao.textContent = form.getAttribute("data-enviando");
    });
  });
})();
