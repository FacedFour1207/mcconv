// Put before the page's own scripts when the page is opened in a browser
// (Linux): the functions the WebView2 window binds (window.mcXxx) become
// requests to mcconv, and its events arrive through /events.
(function () {
  var cfg = /*MCCONV_WEB*/{};
  var ja = function () { return (document.documentElement.lang || '').indexOf('ja') === 0; };
  var t = function (j, e) { return ja() ? j : e; };

  var cover = function (text) {
    if (document.getElementById('mcconv-lost')) return;
    var d = document.createElement('div');
    d.id = 'mcconv-lost';
    d.style.cssText = 'position:fixed;inset:0;z-index:99999;display:flex;align-items:center;justify-content:center;' +
      'background:rgba(0,0,0,.72);color:#fff;font:16px/1.7 system-ui,sans-serif;text-align:center;padding:24px';
    d.textContent = text;
    document.body.appendChild(d);
  };
  var lost = function () {
    cover(t('mcconv が終了しました。もう一度使うときは、mcconv を起動し直してください。このタブは閉じてかまいません。',
      'mcconv has quit. Start mcconv again to use it. You can close this tab.'));
  };
  // mcconv no longer accepts this page (its key is gone from the browser,
  // e.g. the cookies were deleted)
  var denied = function () {
    cover(t('この画面は mcconv につながらなくなりました。このタブを閉じて、mcconv を起動し直してください。',
      'This page can no longer reach mcconv. Close this tab and start mcconv again.'));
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
      if (r.status === 403) denied();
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

  // a block replacement file is downloaded (the Windows window asks where)
  if (!window.mcSaveReplace) {
    window.mcSaveReplace = function (name, content) {
      var a = document.createElement('a');
      a.href = URL.createObjectURL(new Blob([content], { type: 'application/json' }));
      a.download = name;
      document.body.appendChild(a);
      a.click();
      setTimeout(function () { URL.revokeObjectURL(a.href); a.remove(); }, 1000);
      return Promise.resolve(t('ダウンロード (' + name + ')', 'Downloads (' + name + ')'));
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
    var busy = window.__mcBusy || function () {};
    busy(t('ファイルを確認しています…', 'Checking the file…'), f.name);
    // the browser does not tell where the file is: mcconv first looks for
    // the same file in the usual places (then it is opened from there,
    // without sending it); otherwise it is sent
    findSame(f)
      .then(function (p) {
        if (p) {
          busy(t('ワールドを読み込んでいます…', 'Reading the world…'), f.name);
          if (window.__mc) window.__mc({ t: 'drop', paths: [p] });
          return;
        }
        return sendDropped(f, busy);
      })
      .catch(function (e) {
        busy(null);
        window.alert(e && e.full ? e.full : t('ファイルを読めませんでした: ', 'Could not read the file: ') + (e && e.message || e));
      });
  };

  // findSame asks mcconv for the path of the same file (null if not found)
  function findSame(f) {
    var n = Math.min(f.size, 64 * 1024);
    return fetch('/find-drop?name=' + encodeURIComponent(f.name) + '&size=' + f.size + '&mtime=' + (f.lastModified || 0),
      { method: 'POST', headers: { 'X-Mcconv': '1' }, body: f.slice(f.size - n) })
      .then(function (r) { return r.ok ? r.json().then(function (j) { return j.path || null; }) : null; })
      .catch(function () { return null; });
  }

  function sendDropped(f, busy) {
    // first ask whether the file and its unpacked world fit in mcconv's
    // temporary folder, so nothing is written when they do not
    return zipIndexAt(f)
      .then(function (at) {
        if (at === null || f.size - at > 64 * 1024 * 1024) return;
        return fetch('/upload-check?size=' + f.size + '&at=' + at, { method: 'POST', headers: { 'X-Mcconv': '1' }, body: f.slice(at) })
          .then(function (r) { if (r.status === 507) return r.text().then(function (s) { throw { full: s }; }); });
      })
      .then(function () { return send(f, busy); })
      .then(function (j) {
        busy(t('ワールドを読み込んでいます…', 'Reading the world…'), f.name);
        if (window.__mc) window.__mc({ t: 'drop', paths: [j.path] });
      });
  }

  // send posts the file to mcconv, showing how much has gone (fetch cannot
  // tell that, XMLHttpRequest can)
  function send(f, busy) {
    return new Promise(function (resolve, reject) {
      var x = new XMLHttpRequest();
      x.open('POST', '/upload?name=' + encodeURIComponent(f.name));
      x.setRequestHeader('X-Mcconv', '1');
      x.upload.onprogress = function (e) {
        var total = e.lengthComputable ? e.total : f.size;
        busy(t('ファイルを受け取っています… ', 'Receiving the file… ') + Math.floor(e.loaded * 100 / Math.max(total, 1)) + '%',
          size(e.loaded) + ' / ' + size(total) + ' — ' + f.name);
      };
      x.onload = function () {
        // mcconv removed the files dropped before: it took this one, or failed
        // while saving it (a refused one leaves them)
        if ((x.status === 200 || x.status === 500) && window.__mcForgetDrops) window.__mcForgetDrops();
        if (x.status === 200) {
          try { resolve(JSON.parse(x.responseText)); } catch (err) { reject(err); }
        } else reject(x.status === 507 ? { full: x.responseText } : new Error(x.responseText || x.statusText));
      };
      x.onerror = function () { reject(new Error(t('mcconv につながりません', 'mcconv cannot be reached'))); };
      x.send(f);
    });
  }

  function size(n) {
    var u = ['B', 'KB', 'MB', 'GB', 'TB'], i = 0;
    while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
    return (i ? n.toFixed(n < 10 ? 1 : 0) : n) + ' ' + u[i];
  }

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
