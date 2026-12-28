(function () {
  "use strict";

  function renderMath() {
    if (typeof window.renderMathInElement !== "function") {
      return;
    }
    window.renderMathInElement(document.body, {
      delimiters: [
        { left: "$$", right: "$$", display: true },
        { left: "$", right: "$", display: false }
      ],
      throwOnError: false
    });
  }

  function focusAfterSwap(event) {
    var target = event.detail && event.detail.target;
    if (!target) {
      return;
    }
    var focusTarget = target.querySelector("[data-autofocus]");
    if (focusTarget) {
      focusTarget.focus();
    }
  }

  function init() {
    renderMath();
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }

  var taskFormFocus = null;

  document.body.addEventListener("htmx:beforeRequest", function (event) {
    var elt = event.detail && event.detail.elt;
    var form = elt && elt.closest ? elt.closest("#task-check-form") : null;
    if (!form) {
      return;
    }
    var active = document.activeElement;
    if (active && active !== document.body && form.contains(active)) {
      taskFormFocus = active;
    } else {
      taskFormFocus = form.querySelector("input[name='answer']");
    }
  });

  // Ошибка валидации (422) возвращает фрагмент панели результата, поэтому
  // htmx должен заменить контейнер, а не оставлять старую панель.
  document.body.addEventListener("htmx:beforeSwap", function (event) {
    if (event.detail && event.detail.xhr && event.detail.xhr.status === 422) {
      event.detail.shouldSwap = true;
      event.detail.isError = false;
    }
  });

  document.body.addEventListener("htmx:afterSwap", function (event) {
    init();
    focusAfterSwap(event);
  });

  document.body.addEventListener("htmx:afterRequest", function (event) {
    if (!taskFormFocus) {
      return;
    }
    var active = document.activeElement;
    if (!active || active === document.body) {
      var target = taskFormFocus;
      if (!target || !target.isConnected || target.disabled) {
        target = document.querySelector("#task-check-form input[name='answer']");
      }
      if (target && typeof target.focus === "function" && !target.disabled) {
        target.focus();
      }
    }
    taskFormFocus = null;
  });
})();
