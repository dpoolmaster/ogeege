(function () {
  var root = document.querySelector('[data-deadline]');
  if (!root) {
    return;
  }
  var target = Date.parse(root.getAttribute('data-deadline'));
  if (isNaN(target)) {
    return;
  }
  var output = root.querySelector('[data-trial-remaining]');
  var timer = null;

  function render() {
    var left = target - Date.now();
    if (left < 0) {
      left = 0;
    }
    var total = Math.floor(left / 1000);
    var hours = Math.floor(total / 3600);
    var minutes = Math.floor((total % 3600) / 60);
    var seconds = total % 60;
    if (!output) {
      return;
    }
    if (left <= 0) {
      output.textContent = 'Время истекло';
      if (timer !== null) {
        clearInterval(timer);
      }
      return;
    }
    if (hours > 0) {
      output.textContent = hours + ' ч ' + minutes + ' мин';
      return;
    }
    output.textContent = minutes + ' мин ' + seconds + ' с';
  }

  render();
  timer = setInterval(render, 1000);
})();
