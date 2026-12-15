(function () {
    var button = document.getElementById("save");
    var library = document.getElementById("library");
    var url = button.getAttribute("data-url");
    var initial = Number(button.getAttribute("data-progress"));
    var saved, current, timer, busy = false, leaving = false, nextSave = 0;

    function range() {
        var root = document.documentElement;
        return Math.max(0, Math.max(root.scrollHeight, document.body.scrollHeight) -
            (window.innerHeight || root.clientHeight));
    }

    function position() {
        var height = range();
        var y = window.pageYOffset || document.documentElement.scrollTop || document.body.scrollTop;
        if (!height) return initial;
        return Math.round(Math.max(0, Math.min(1, y / height)) * 10000) / 10000;
    }

    function show(label) {
        var text = label + " " + Math.round(current * 100) + "%";
        if (button.textContent !== text) button.textContent = text;
    }

    function payload() {
        return JSON.stringify({reading_progress: current});
    }

    function save() {
        clearTimeout(timer);
        if (busy) return;
        if (current === saved) {
            show("Saved");
            if (leaving) window.location.href = leaving;
            return;
        }
        var sent = current;
        var controller = window.AbortController && new AbortController();
        var timeout = setTimeout(function () {
            if (controller) controller.abort();
            finish(false);
        }, 20000);
        busy = true;
        nextSave = Date.now() + 3000;
        show("Saving");
        var options = {
            method: "POST",
            headers: {"Content-Type": "application/json"},
            body: payload()
        };
        if (controller) options.signal = controller.signal;
        fetch(url, options).then(function (response) {
            finish(response.status === 204);
        }, function () {
            finish(false);
        });

        function finish(ok) {
            // Older browsers may finish a request after the timeout.
            if (timeout === null) return;
            clearTimeout(timeout);
            timeout = null;
            busy = false;
            if (!ok) {
                if (leaving && window.confirm("Save failed. Leave without saving?")) {
                    window.location.href = leaving;
                }
                leaving = false;
                show("Retry");
                return;
            }
            saved = sent;
            if (current === saved || leaving) save();
            else schedule();
        }
    }

    function schedule() {
        clearTimeout(timer);
        show(current === saved && !busy ? "Saved" : "Save");
        timer = setTimeout(save, Math.max(900, nextSave - Date.now()));
    }

    function track() {
        var value = position();
        if (current === value) return;
        current = value;
        schedule();
    }

    if ("scrollRestoration" in history) history.scrollRestoration = "manual";
    window.addEventListener("load", function () {
        window.scrollTo(0, Math.round(initial * range()));
        // Compare with the actual restored pixel, avoiding a write on load.
        saved = current = position();
        if (!window.fetch) {
            show("Read only");
            return;
        }
        show("Saved");
        button.disabled = false;
        button.onclick = function () {
            track();
            save();
        };
        library.onclick = document.getElementById("manage").onclick = function () {
            track();
            leaving = this.href;
            save();
            return false;
        };
        window.addEventListener("scroll", track, false);
        // Some touch browsers report a swipe only once momentum has settled.
        window.addEventListener("touchend", function () { setTimeout(track, 400); }, false);
        window.addEventListener("pagehide", function () {
            if (busy || current === saved || !navigator.sendBeacon || !window.Blob) return;
            navigator.sendBeacon(url, new Blob([payload()], {type: "application/json"}));
        }, false);
    }, false);
}());
