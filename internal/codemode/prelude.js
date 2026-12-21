// The v4 guest prelude: the only JavaScript the model never wrote. It defines
// the guest API (`tools.read`, `tools.search`, `tools.ls`, `tools.batchRead`,
// `tools.stageWrite`, `tools.stageEdit`, `tools.shell`, `tools.mcp.call`,
// `tools.mcp.search`, `tools.mcp.describe`, `tools.web.search`,
// `tools.web.fetch`, `text`, `log`, `searchTools`,
// `describeTool`), encodes one ID-bearing host
// frame per call, invokes the single import (`moca.invoke`) and decodes the
// typed answer.
//
// It runs inside QuickJS-NG under the reactor, which wraps the whole source in
// `(async () => { … })()`: every call is written `await tools.…` and v4 returns
// plain values, so awaiting is valid and never promises overlap. Programs are
// synchronous in order; a read batch is `tools.batchRead([...])`, executed
// serially by the host — never `Promise.all` over individual calls.
//
// Placeholders (__API__, __REQ_MAX__, __RES_MAX__, __BATCH_MAX__) are
// substituted by prelude.go from abi.json; the file is not valid on its own by
// design. The API table IS the catalog: the methods, the argument check,
// `searchTools` and `describeTool` all come from it, so a declared capability
// cannot be dead code and an undeclared one cannot be called.

(function () {
  "use strict";

  // ---- the raw reactor globals: captured, then removed --------------------
  // moca_host.c installs five functions on the global object: four byte-level
  // views over linear memory and the invoke import itself. Guest code must
  // never see them: a visible alloc/store pair lets a script write a frame it
  // was not granted, and a visible invoke lets it skip the id, the argument
  // check and the catalog. Each one is captured into this closure and deleted
  // from the global object before any model source runs.
  var __alloc = globalThis.__moca_alloc;
  var __free = globalThis.__moca_free;
  var __store = globalThis.__moca_store;
  var __slice = globalThis.__moca_slice;
  var __invoke = globalThis.__moca_invoke;
  delete globalThis.__moca_alloc;
  delete globalThis.__moca_free;
  delete globalThis.__moca_store;
  delete globalThis.__moca_slice;
  delete globalThis.__moca_invoke;
  // ---- nothing below this line may name a raw reactor global --------------

  var API = __API__;
  var REQ_MAX = __REQ_MAX__, RES_MAX = __RES_MAX__, BATCH_MAX = __BATCH_MAX__;

  // The frame id: 1 for the first call of this program, +1 for each one after.
  // The host transports it and echoes it back; it grants nothing.
  var id = 0;

  // fields/required/types derived once from the ABI's argument declarations.
  var FIELDS = {}, REQUIRED = {}, TYPES = {};
  (function () {
    for (var k in API) {
      if (!Object.prototype.hasOwnProperty.call(API, k)) { continue; }
      var a = API[k].args, f = [], r = [], t = {};
      for (var i = 0; i < a.length; i++) {
        f.push(a[i].name);
        if (a[i].required) { r.push(a[i].name); }
        t[a[i].name] = a[i].type;
      }
      FIELDS[k] = f; REQUIRED[k] = r; TYPES[k] = t;
    }
  })();

  function utf8encode(s) {
    var out = [], i, c;
    for (i = 0; i < s.length; i++) {
      c = s.charCodeAt(i);
      if (c < 0x80) { out.push(c); }
      else if (c < 0x800) { out.push(0xc0 | (c >> 6), 0x80 | (c & 0x3f)); }
      else if (c >= 0xd800 && c <= 0xdbff && i + 1 < s.length) {
        var d = s.charCodeAt(i + 1);
        if (d >= 0xdc00 && d <= 0xdfff) {
          var cp = 0x10000 + ((c - 0xd800) << 10) + (d - 0xdc00);
          out.push(0xf0 | (cp >> 18), 0x80 | ((cp >> 12) & 0x3f), 0x80 | ((cp >> 6) & 0x3f), 0x80 | (cp & 0x3f));
          i++;
        } else {
          out.push(0xef, 0xbf, 0xbd); // lone high surrogate -> U+FFFD
        }
      } else if (c >= 0xd800 && c <= 0xdfff) {
        out.push(0xef, 0xbf, 0xbd);
      } else {
        out.push(0xe0 | (c >> 12), 0x80 | ((c >> 6) & 0x3f), 0x80 | (c & 0x3f));
      }
    }
    return out;
  }

  function utf8decode(bytes, n) {
    var s = "", i = 0, c, c2, c3, c4, cp;
    while (i < n) {
      c = bytes[i++];
      if (c < 0x80) {
        s += String.fromCharCode(c);
      } else if (c < 0xe0) {
        c2 = bytes[i++];
        s += String.fromCharCode(((c & 0x1f) << 6) | (c2 & 0x3f));
      } else if (c < 0xf0) {
        c2 = bytes[i++]; c3 = bytes[i++];
        s += String.fromCharCode(((c & 0x0f) << 12) | ((c2 & 0x3f) << 6) | (c3 & 0x3f));
      } else {
        c2 = bytes[i++]; c3 = bytes[i++]; c4 = bytes[i++];
        cp = (((c & 0x07) << 18) | ((c2 & 0x3f) << 12) | ((c3 & 0x3f) << 6) | (c4 & 0x3f)) - 0x10000;
        s += String.fromCharCode(0xd800 + (cp >> 10), 0xdc00 + (cp & 0x3ff));
      }
    }
    return s;
  }

  var resPtr = __alloc(RES_MAX);
  if (!resPtr) { throw { name: "InternalError", message: "out of memory" }; }

  function fail(cls, message) { throw { class: cls, message: message }; }

  // call writes exactly one frame and returns its decoded reply. Exactly one
  // program is in flight per process, so the request and response buffers are
  // reused without a lock: the reply is copied out before the next call.
  //
  // The id is committed only once the frame has left the guest: an argument
  // that cannot be encoded, or a frame over REQ_MAX, is a local failure the
  // host never sees, so it must not consume an id — a burned id desynchronises
  // the host's "ids start at 1 and increase by one" check for the rest of the
  // program, and the host never advances past a refused gap.
  function call(op, name, args) {
    var next = id + 1;
    /* __FRAME_FIELDS__ id,op,name,args */
    var frame = { id: next, op: op, name: name, args: args === undefined ? null : args };
    var req = utf8encode(JSON.stringify(frame));
    if (req.length > REQ_MAX) { fail("limit", "the request frame is " + req.length + " bytes; the limit is " + REQ_MAX); }
    var reqPtr = __alloc(req.length);
    if (!reqPtr) { throw { name: "InternalError", message: "out of memory" }; }
    for (var i = 0; i < req.length; i++) { __store(reqPtr + i, req[i]); }
    var n = __invoke(reqPtr, req.length, resPtr, RES_MAX);
    __free(reqPtr);
    // -1: the host consumed the frame but could not fit a refusal in the reply
    // buffer; -2: the host never looked at it (malformed frame, bad pointer).
    if (n === -1) { id = next; fail("limit", "the reply is larger than " + RES_MAX + " bytes"); }
    if (n < 0) { fail("mismatch", "the host refused a malformed frame"); }
    id = next;
    var reply = JSON.parse(utf8decode(__slice(resPtr, n), n));
    if (reply.id !== id) { fail("mismatch", "the host answered frame " + reply.id + ", not " + id); }
    return reply;
  }

  // invoke is one capability call: a typed error reply is thrown as-is, so the
  // host's class reaches Go intact (host.go resolves it against the reply it
  // actually sent, not against this object).
  function invoke(op, name, args) {
    var r = call(op, name, args);
    if (r.error) { throw r.error; }
    return r.value;
  }

  // checkArgs rejects a field the ABI does not declare — a `next` cursor, a
  // typo — before any host call, so a bad call is never dispatched and never
  // charged.
  function checkArgs(name, a) {
    if (a === undefined || a === null) { a = {}; }
    if (typeof a !== "object" || Array.isArray(a)) {
      fail("invalid_args", name + " takes an object of named fields (" + FIELDS[name].join(", ") + ")");
    }
    var k, i;
    for (k in a) {
      if (Object.prototype.hasOwnProperty.call(a, k) && FIELDS[name].indexOf(k) < 0) {
        fail("invalid_args", name + " does not accept " + JSON.stringify(k) + " (fields: " + FIELDS[name].join(", ") + ")");
      }
    }
    for (i = 0; i < REQUIRED[name].length; i++) {
      if (a[REQUIRED[name][i]] === undefined || a[REQUIRED[name][i]] === null) {
        fail("invalid_args", name + " requires " + JSON.stringify(REQUIRED[name][i]));
      }
    }
    checkTypes(name, a);
    return a;
  }

  function checkTypes(name, a) {
    var t = TYPES[name], k, v, want, ok;
    for (k in a) {
      if (!Object.prototype.hasOwnProperty.call(a, k)) { continue; }
      v = a[k];
      if (v === undefined || v === null) { continue; }
      want = t[k];
      ok = want === "string" ? typeof v === "string"
        : want === "integer" ? (typeof v === "number" && Math.floor(v) === v)
        : want === "boolean" ? typeof v === "boolean"
        : want === "array" ? Array.isArray(v)
        : true;
      if (!ok) { fail("invalid_args", name + "." + k + " must be a " + want); }
    }
  }

  function method(full) {
    var spec = API[full];
    return function (a) { return invoke(spec.op, spec.frame, checkArgs(full, a)); };
  }

  // batchRead is one host call carrying 1–64 local requests: the host runs them
  // serially, in order, and answers one typed result per element. It accepts
  // the positional form the plan documents and the object form the ABI declares.
  function batchRead(requests) {
    var reqs = requests;
    if (reqs !== undefined && reqs !== null && !Array.isArray(reqs)) {
      reqs = checkArgs("tools.batchRead", reqs).requests;
    }
    if (!Array.isArray(reqs)) { fail("invalid_args", "tools.batchRead takes an array of {tool, args} requests"); }
    if (reqs.length < 1 || reqs.length > BATCH_MAX) {
      fail("invalid_args", "tools.batchRead takes 1-" + BATCH_MAX + " requests, not " + reqs.length);
    }
    return invoke(API["tools.batchRead"].op, API["tools.batchRead"].frame, { requests: reqs });
  }

  // Every declared method becomes tools.<name>, nested as its path says
  // (tools.web.fetch). The table is the only source: no method is written by
  // hand here, so the catalog and the surface cannot disagree.
  var tools = {};
  (function () {
    var names = Object.keys(API).sort();
    for (var i = 0; i < names.length; i++) {
      var full = names[i], path = full.split("."), node = tools, j;
      for (j = 1; j < path.length - 1; j++) {
        if (!Object.prototype.hasOwnProperty.call(node, path[j])) { node[path[j]] = {}; }
        node = node[path[j]];
      }
      node[path[path.length - 1]] = full === "tools.batchRead" ? batchRead : method(full);
    }
  })();

  // guard makes every level of tools frozen and answers an unknown property
  // with a typed refusal: a typo must not silently yield undefined, and it must
  // not reach the host either.
  function guard(node, prefix) {
    var keys = Object.keys(node), i;
    for (i = 0; i < keys.length; i++) {
      if (typeof node[keys[i]] === "object" && node[keys[i]] !== null) {
        node[keys[i]] = guard(node[keys[i]], prefix + "." + keys[i]);
      }
    }
    Object.preventExtensions(node);
    return new Proxy(node, {
      get: function (t, k) {
        if (typeof k !== "string") { return undefined; }
        if (Object.prototype.hasOwnProperty.call(t, k)) { return t[k]; }
        fail("invalid_args", "unknown " + prefix + "." + k + " (available: " + Object.keys(t).join(", ") + ")");
      }
    });
  }

  globalThis.tools = guard(tools, "tools");

  // text and log are host-recorded events: the host keeps what was accepted even
  // if the program later throws, and charges both against maxOutputBytes.
  globalThis.text = function (v) { invoke("text", "", typeof v === "string" ? v : String(v)); return null; };
  globalThis.log = function (v) { invoke("log", "", String(v)); return null; };

  // searchTools and describeTool answer from the static catalog, in the guest:
  // a local lookup starts no server and costs no host call. Remote discovery is
  // the live lane's tools.mcp.search/describe; an object argument here keeps
  // the positional contract and points at them instead of pretending to search.
  globalThis.searchTools = function (query) {
    if (query !== undefined && query !== null && typeof query === "object") {
      fail("invalid_args", "searchTools takes a query string; remote discovery is tools.mcp.search({server?, query})");
    }
    var needle = String(query === undefined ? "" : query).toLowerCase();
    var names = Object.keys(API).sort(), out = [];
    for (var i = 0; i < names.length; i++) {
      var s = API[names[i]];
      if (needle === "" || names[i].toLowerCase().indexOf(needle) >= 0 || s.summary.toLowerCase().indexOf(needle) >= 0) {
        out.push({ name: names[i], summary: s.summary });
      }
    }
    return out;
  };

  globalThis.describeTool = function (name) {
    if (name !== undefined && name !== null && typeof name === "object") {
      fail("invalid_args", "describeTool takes a catalog name; remote discovery is tools.mcp.describe({server, tool})");
    }
    var key = String(name === undefined ? "" : name), i, out = [];
    if (!Object.prototype.hasOwnProperty.call(API, key) && Object.prototype.hasOwnProperty.call(API, "tools." + key)) {
      key = "tools." + key;
    }
    if (!Object.prototype.hasOwnProperty.call(API, key)) {
      fail("invalid_args", "unknown tool " + JSON.stringify(name) + " (available: " + Object.keys(API).sort().join(", ") + ")");
    }
    var s = API[key];
    for (i = 0; i < s.args.length; i++) {
      out.push({ name: s.args[i].name, type: s.args[i].type, required: s.args[i].required, doc: s.args[i].doc });
    }
    return { name: key, frame: s.frame, summary: s.summary, args: out, returns: s.returns, example: s.example };
  };
})();
