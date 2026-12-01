// Put before the page's own scripts when the page is opened in a browser
// (Linux): the functions the WebView2 window binds (window.mcXxx) become
// requests to mcconv, and its events arrive through /events.
(function () {
  var cfg = /*MCCONV_WEB*/{};
  var ja = function () { return (document.documentElement.lang || '').indexOf('ja') === 0; };
  var t = function (j, e) { return ja() ? j : e; };

  var lost = function () {
    if (document.getElementById('mcconv-lost')) return;
    var d = document.createElement('div');
    d.id = 'mcconv-lost';
    d.style.cssText = 'position:fixed;inset:0;z-index:99999;display:flex;align-items:center;justify-content:center;' +
      'background:rgba(0,0,0,.72);color:#fff;font:16px/1.7 system-ui,sans-serif;text-align:center;padding:24px';
    d.textContent = t('mcconv が終了しました。もう一度使うときは、mcconv を起動し直してください。このタブは閉じてかまいません。',
      'mcconv has quit. Start mcconv again to use it. You can close this tab.');
    document.body.appendChild(d);
  };

  // events; calls wait until the stream is open so that none is missed
  var ready = new Promise(function (resolve) {
    var es = new EventSource('/events');
    var fails = 0;
    es.onopen = function () { fails = 0; resolve(); };
    es.onmessage = function (e) {
      var ev;
      try { ev = JSON.parse(e.data); } catch (x) { return; }
      if (window.__mc) window.__mc(ev);
    };
    es.onerror = function () { if (++fails >= 3) { es.close(); lost(); } };
    setTimeout(resolve, 3000);
  });

  var call = function (name, args) {
    return ready.then(function () {
      return fetch('/call/' + name, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Mcconv': '1' },
        body: JSON.stringify(args)
      });
    }).then(function (r) {
      if (!r.ok) throw new Error('mcconv: HTTP ' + r.status);
      return r.json();
    }, function (e) { lost(); throw e; }).then(function (j) {
      if (j.e !== undefined) throw new Error(j.e);
      return j.r === undefined ? null : j.r;
    });
  };
  (cfg.names || []).forEach(function (name) {
    window[name] = function () { return call(name, Array.prototype.slice.call(arguments)); };
  });

  // without a dialog program (zenity / kdialog) the path is typed in
  if (!cfg.dialog) {
    var ask = function (title, initial) {
      var p = window.prompt(title + '\n' + t('パスを入力してください (例: ', 'Type the path (for example ') + cfg.example + ')', initial || '');
      return Promise.resolve((p || '').trim());
    };
    window.mcPickFolder = function (title, initial) { return ask(title, initial); };
    window.mcPickWorldFile = function () {
      return ask(t('変換するワールドのファイル (.mcworld / .zip)', 'The world file to convert (.mcworld / .zip)'), '');
    };
  }

  // dropped files: the browser never tells the path, so the file is sent
  // to mcconv, which keeps it in a temporary folder
  window.__mcUpload = function (dt) {
    var items = dt.items ? Array.prototype.slice.call(dt.items) : [];
    for (var i = 0; i < items.length; i++) {
      var en = items[i].webkitGetAsEntry && items[i].webkitGetAsEntry();
      if (en && en.isDirectory) {
        window.alert(t('フォルダは落とせません。「フォルダから開く」を使ってください。',
          'Folders cannot be dropped here. Use "Open a folder".'));
        return;
      }
    }
    var files = Array.prototype.slice.call(dt.files || []).filter(function (f) { return /\.(mcworld|zip)$/i.test(f.name); });
    if (!files.length) {
      window.alert(t('.mcworld か .zip のファイルを落としてください。', 'Drop a .mcworld or .zip file.'));
      return;
    }
    var f = files[0];
    // first ask whether the file and its unpacked world fit in mcconv's
    // temporary folder, so nothing is written when they do not
    zipIndexAt(f)
      .then(function (at) {
        if (at === null || f.size - at > 64 * 1024 * 1024) return;
        return fetch('/upload-check?size=' + f.size + '&at=' + at, { method: 'POST', headers: { 'X-Mcconv': '1' }, body: f.slice(at) })
          .then(function (r) { if (r.status === 507) return r.text().then(function (s) { throw { full: s }; }); });
      })
      .then(function () { return fetch('/upload?name=' + encodeURIComponent(f.name), { method: 'POST', headers: { 'X-Mcconv': '1' }, body: f }); })
      .then(function (r) {
        if (r.ok) return r.json();
        return r.text().then(function (s) { throw r.status === 507 ? { full: s } : new Error(s); });
      })
      .then(function (j) { if (window.__mc) window.__mc({ t: 'drop', paths: [j.path] }); })
      .catch(function (e) {
        window.alert(e && e.full ? e.full : t('ファイルを読めませんでした: ', 'Could not read the file: ') + (e && e.message || e));
      });
  };

  // zipIndexAt finds where the list of files of a zip starts (null when it
  // cannot tell; then the check is skipped)
  function zipIndexAt(f) {
    var n = Math.min(f.size, 65557);
    return f.slice(f.size - n).arrayBuffer().then(function (buf) {
      var v = new DataView(buf);
      for (var i = buf.byteLength - 22; i >= 0; i--) {
        if (v.getUint32(i, true) !== 0x06054b50) continue;
        var at = v.getUint32(i + 16, true);
        if (at !== 0xffffffff) return at;
        // ZIP64: the real start is in the ZIP64 end record
        if (i < 20 || v.getUint32(i - 20, true) !== 0x07064b50) return null;
        var rec = Number(v.getBigUint64(i - 12, true));
        return f.slice(rec, rec + 56).arrayBuffer().then(function (b2) {
          var v2 = new DataView(b2);
          return b2.byteLength === 56 && v2.getUint32(0, true) === 0x06064b50 ? Number(v2.getBigUint64(48, true)) : null;
        });
      }
      return null;
    }).catch(function () { return null; });
  }
})();
