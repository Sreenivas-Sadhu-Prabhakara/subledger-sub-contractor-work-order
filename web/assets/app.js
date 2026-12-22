/* SubLedger — the whole interface. No framework, no dependency, no network
   call to anywhere but this binary.

   One rule runs through every <select> built in this file: the option carries
   an explicit value attribute, and a placeholder carries value="". An option
   with no value submits its own label text, and in this catalog that bug has
   already shipped a register exported from a filter reading "— all —". Every
   selection is checked here before it is sent and again on the server. */
(function () {
  "use strict";

  var state = null;          /* /api/state */
  var statement = null;      /* the statement currently on screen */
  var currency = { symbol: "₹", minorName: "paise", code: "INR" };

  /* ---------- small helpers ---------- */

  function $(id) { return document.getElementById(id); }

  function text(node, value) { node.textContent = value == null ? "" : String(value); return node; }

  function el(tag, className, content) {
    var node = document.createElement(tag);
    if (className) { node.className = className; }
    if (content != null) { node.textContent = String(content); }
    return node;
  }

  function flash(message, bad) {
    var box = $("flash");
    text(box, message);
    box.dataset.bad = bad ? "true" : "false";
    box.hidden = !message;
  }

  /* money() renders whole minor units the way the Go side does: Indian
     grouping for the rupee (12,34,567.00), Western for the peso. */
  function money(minor) {
    if (minor == null || isNaN(minor)) { return "—"; }
    var sign = minor < 0 ? "-" : "";
    var v = Math.abs(Math.round(minor));
    var whole = String(Math.floor(v / 100));
    var frac = String(v % 100).padStart(2, "0");
    var grouped;
    if (currency.code === "INR" && whole.length > 3) {
      var head = whole.slice(0, whole.length - 3), tail = whole.slice(whole.length - 3), parts = [];
      while (head.length > 2) { parts.unshift(head.slice(-2)); head = head.slice(0, -2); }
      if (head) { parts.unshift(head); }
      grouped = parts.join(",") + "," + tail;
    } else {
      grouped = whole.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    }
    return sign + currency.symbol + grouped + "." + frac;
  }

  /* qty() renders thousandths with no more decimals than it needs. */
  function qty(thousandths) {
    if (thousandths == null) { return "0"; }
    var sign = thousandths < 0 ? "-" : "";
    var v = Math.abs(thousandths);
    var whole = Math.floor(v / 1000), frac = String(v % 1000).padStart(3, "0").replace(/0+$/, "");
    return sign + whole + (frac ? "." + frac : "");
  }

  function pct(bps) {
    if (!bps) { return "0%"; }
    var whole = Math.floor(bps / 100), frac = bps % 100;
    if (frac === 0) { return whole + "%"; }
    if (frac % 10 === 0) { return whole + "." + (frac / 10) + "%"; }
    return whole + "." + String(frac).padStart(2, "0") + "%";
  }

  // On a phone each row is stacked, so every cell carries its column's name.
  function labelCells(table) {
    var heads = table.tHead.rows[0].cells;
    Array.prototype.forEach.call(table.tBodies[0].rows, function (tr) {
      Array.prototype.forEach.call(tr.cells, function (c, i) { if (heads[i].textContent) { c.setAttribute("data-label", heads[i].textContent); } });
    });
  }

  function api(method, path, body) {
    var options = { method: method, headers: { "Accept": "application/json" } };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().catch(function () {
        throw new Error("the tool returned something that is not JSON (HTTP " + response.status + ")");
      }).then(function (payload) {
        if (!response.ok) { throw new Error(payload.error || ("HTTP " + response.status)); }
        return payload;
      });
    });
  }

  /* fill() rebuilds a <select>. Every option gets an explicit value; the
     placeholder's value is the empty string, never its label. */
  function fill(select, items, placeholder, selected) {
    var keep = selected !== undefined ? selected : select.value;
    select.textContent = "";
    if (placeholder != null) {
      var blank = el("option", null, placeholder);
      blank.value = "";
      select.appendChild(blank);
    }
    items.forEach(function (item) {
      var option = el("option", null, item.label);
      option.value = item.value;      /* explicit, always */
      select.appendChild(option);
    });
    if (keep && items.some(function (i) { return i.value === keep; })) { select.value = keep; }
    else if (placeholder == null && items.length) { select.value = items[0].value; }
  }

  function orderOptions() {
    return (state.orders || []).map(function (order) {
      return { value: order.number, label: order.number + " — " + order.contractor + " — " + order.scope.slice(0, 48) };
    });
  }

  function orderByNumber(number) {
    var found = null;
    (state.orders || []).forEach(function (order) { if (order.number === number) { found = order; } });
    return found;
  }

  /* ---------- tabs ---------- */

  function showTab(name) {
    ["panel", "statement", "post", "issue", "people", "settings"].forEach(function (tab) {
      $("panel-" + tab).hidden = tab !== name;
    });
    document.querySelectorAll(".tabs button").forEach(function (button) {
      button.setAttribute("aria-pressed", String(button.dataset.tab === name));
    });
    if (name === "panel") { loadBoard(); }
    if (name === "statement") { loadStatement(); }
    if (name === "post") { loadEntries(); }
  }

  /* ---------- the board ---------- */

  function loadBoard() {
    api("GET", "/api/panel").then(function (payload) {
      var box = $("board");
      box.textContent = "";
      if (!payload.rows || !payload.rows.length) {
        box.appendChild(el("p", "empty", "No work order has been issued yet. Add a contractor, then issue the order that writes down the rate you agreed."));
        return;
      }
      var rank = { recovery: 0, "nothing-measured": 1, payable: 2, "nothing-due": 3, settled: 4 };
      payload.rows.slice().sort(function (a, b) { return (rank[a.outcome] || 9) - (rank[b.outcome] || 9); })
        .forEach(function (row) { box.appendChild(boardCard(row)); });
    }).catch(function (err) { flash(err.message, true); });
  }

  function boardCard(row) {
    var card = el("div", "wo " + row.outcome);
    var heading = el("h3", null, row.order.number + " — " + (row.contractor || row.order.contractor));
    if (row.draft) { heading.appendChild(el("span", "stamp", "DRAFT")); }
    card.appendChild(heading);
    card.appendChild(el("p", "headline", row.headline));
    var figs = el("div", "figs");
    /* A bare minus sign on a summary figure invites the reader to see a
       payment that went wrong. Where the net is negative the figure is
       positive and the label says whose money it is. */
    var net = row.accounts.net < 0
      ? { k: "Recoverable from him", v: money(-row.accounts.net), cls: "bad" }
      : { k: "Due to him", v: money(row.accounts.net), cls: "" };
    [
      { k: "Measured", v: row.accounts.measured ? money(row.accounts.earned) : "\u2014", cls: row.accounts.measured ? "" : "warn" },
      { k: "Retention held", v: money(row.accounts.retentionHeld), cls: row.accounts.retentionHeld ? "warn" : "" },
      { k: "Advance outstanding", v: money(row.accounts.advanceOutstanding), cls: row.accounts.advanceOutstanding ? "warn" : "" },
      net
    ].forEach(function (fig) {
      var cell = el("div", fig.cls);
      cell.appendChild(el("b", null, fig.v));
      cell.appendChild(document.createTextNode(fig.k));
      figs.appendChild(cell);
    });
    card.appendChild(figs);
    var meta = row.order.scope;
    if (row.closed) { meta += " · closed"; }
    if (row.flags) { meta += " · " + row.flags + " flag" + (row.flags === 1 ? "" : "s"); }
    card.appendChild(el("p", "meta", meta));
    return card;
  }

  /* ---------- the settlement statement ---------- */

  function loadStatement() {
    var order = $("st-order").value;
    var box = $("statement");
    if (!order) {
      box.textContent = "";
      box.appendChild(el("p", "empty", "Choose a work order."));
      return;
    }
    var path = "/api/settlement?order=" + encodeURIComponent(order);
    if ($("st-asof").value) { path += "&asOf=" + encodeURIComponent($("st-asof").value); }
    api("GET", path).then(function (payload) {
      statement = payload;
      renderStatement(payload);
      $("x-statement").href = path.replace("/api/settlement", "/api/settlement.csv");
    }).catch(function (err) { flash(err.message, true); });
  }

  function renderStatement(s) {
    var box = $("statement");
    box.textContent = "";

    var verdict = el("div", "verdict " + s.outcome);
    var kicker = el("p", "k", s.outcome.replace(/-/g, " "));
    if (s.draft) { kicker.appendChild(el("span", "stamp", "DRAFT")); }
    verdict.appendChild(kicker);
    verdict.appendChild(el("p", "v", s.headline));
    (s.narrative || []).forEach(function (line) { verdict.appendChild(el("p", "say", line)); });
    (s.draftReasons || []).forEach(function (line) { verdict.appendChild(el("p", "say", line)); });
    box.appendChild(verdict);

    box.appendChild(el("p", "meta", (s.builder || "—") + (s.site ? " · " + s.site : "") +
      " · " + s.payee.code + " " + s.payee.name + (s.payee.trade ? " (" + s.payee.trade + ")" : "") +
      " · issued " + s.order.issuedOn + " · as at " + s.asOf +
      (s.closed ? " · closed " + s.closedOn : "")));

    box.appendChild(statementTable(s));

    var blocks = el("div", "blocks");
    blocks.appendChild(retentionBlock(s));
    blocks.appendChild(advanceBlock(s));
    box.appendChild(blocks);

    box.appendChild(itemTable(s));

    if ((s.flags || []).length) {
      box.appendChild(el("h3", null, "Read this before you pay"));
      var flags = el("ul", "flags");
      s.flags.forEach(function (flag) { flags.appendChild(el("li", null, flag)); });
      box.appendChild(flags);
    }
    if (!s.final && (s.finalBlockers || []).length) {
      box.appendChild(el("h3", null, "Not a final settlement because"));
      var blockers = el("ul", "plain");
      s.finalBlockers.forEach(function (item) { blockers.appendChild(el("li", null, item)); });
      box.appendChild(blockers);
    }
  }

  function statementTable(s) {
    var wrap = el("div", "tablewrap");
    var table = el("table", "statement");
    var head = el("tr");
    ["", "Amount", "From lines"].forEach(function (label, i) {
      var cell = el("th", i === 1 ? "num" : null, label);
      head.appendChild(cell);
    });
    table.appendChild(el("thead")).appendChild(head);
    var body = el("tbody");
    s.lines.forEach(function (line) {
      var row = el("tr", line.role);
      var label = el("td");
      var prefix = line.role === "less" ? "less " : (line.role === "plus" ? "" : "");
      label.appendChild(document.createTextNode(prefix + line.label));
      if (line.note) { label.appendChild(el("span", "why", line.note)); }
      row.appendChild(label);
      row.appendChild(el("td", "num", (line.role === "less" && line.amount ? "− " : "") + money(line.amount)));
      row.appendChild(el("td", "src", (line.sources || []).join(" ")));
      body.appendChild(row);
    });
    table.appendChild(body);
    wrap.appendChild(table);
    return wrap;
  }

  function retentionBlock(s) {
    var block = el("div", "block");
    block.appendChild(el("h3", null, "Retention — " + s.retention.rateDisplay + " of every bill"));
    var list = el("dl");
    [["Withheld", s.retention.withheld], ["Released", s.retention.released],
     ["Forfeited", s.retention.forfeited], ["Still held", s.retention.held]].forEach(function (pair) {
      list.appendChild(el("dt", null, pair[0]));
      list.appendChild(el("dd", null, money(pair[1])));
    });
    block.appendChild(list);
    block.appendChild(el("p", null, s.retention.heldAsText));
    (s.retention.history || []).forEach(function (event) {
      block.appendChild(el("p", null, (event.kind === "retain-forfeit" ? "Forfeited " : "Released ") +
        event.display + " on " + event.on + " — " + event.event + (event.reversed ? " (reversed)" : "")));
    });
    return block;
  }

  function advanceBlock(s) {
    var block = el("div", "block");
    block.appendChild(el("h3", null, "Advance account — kept apart from the work"));
    var list = el("dl");
    [["Advanced", s.advance.advanced], ["Recovered", s.advance.recovered],
     ["Outstanding", s.advance.outstanding], ["Covered by measured work", s.advance.recoverableNow],
     ["Not covered by work", s.advance.notCoveredByWork]].forEach(function (pair) {
      list.appendChild(el("dt", null, pair[0]));
      list.appendChild(el("dd", null, money(pair[1])));
    });
    block.appendChild(list);
    block.appendChild(el("p", null, s.advance.notCoveredByWork
      ? "An advance is not a payment for work. The part no measured work covers is money owed back to you, not something the contractor has been paid."
      : "An advance is not a payment for work. It is recovered against measured work, and every recovery is its own line."));
    return block;
  }

  function itemTable(s) {
    var wrap = el("div", "tablewrap");
    wrap.appendChild(el("h3", null, "Items of the work order"));
    var table = el("table", "rows");
    var head = el("tr");
    ["Item", "Description", "Unit", "Rate at issue", "Rate now", "Ordered", "Measured", "Earned", "Retention", "Where it stands"]
      .forEach(function (label) { head.appendChild(el("th", null, label)); });
    table.appendChild(el("thead")).appendChild(head);
    var body = el("tbody");
    s.items.forEach(function (item) {
      var row = el("tr");
      row.appendChild(el("td", null, item.ref));
      row.appendChild(el("td", "wrap", item.desc));
      row.appendChild(el("td", null, item.unit));
      row.appendChild(el("td", "num", money(item.issueRate)));
      row.appendChild(el("td", "num", money(item.rateNow) + (item.revised ? " ✦" : "")));
      row.appendChild(el("td", "num", item.orderedQty ? qty(item.orderedQty) : "—"));
      row.appendChild(el("td", "num", qty(item.measuredQty)));
      row.appendChild(el("td", "num", money(item.earned)));
      row.appendChild(el("td", "num", money(item.retention)));
      row.appendChild(el("td", "wrap", item.status));
      body.appendChild(row);
    });
    table.appendChild(body);
    labelCells(table);
    wrap.appendChild(table);
    return wrap;
  }

  /* ---------- the lines already posted ---------- */

  function loadEntries() {
    var order = $("l-order").value;
    var path = order ? "/api/entries?order=" + encodeURIComponent(order) : "/api/entries";
    api("GET", path).then(function (payload) {
      var box = $("entries");
      box.textContent = "";
      if (!payload.entries || !payload.entries.length) {
        box.appendChild(el("p", "empty", "No line has been posted yet."));
        return;
      }
      var wrap = el("div", "tablewrap");
      var table = el("table", "rows");
      var head = el("tr");
      ["#", "Order", "Kind", "Happened", "Written up", "Item", "Qty", "Rate", "Amount", "Retention", "Why / event", ""]
        .forEach(function (label) { head.appendChild(el("th", null, label)); });
      table.appendChild(el("thead")).appendChild(head);
      var body = el("tbody");
      payload.entries.slice().reverse().forEach(function (entry) {
        body.appendChild(entryRow(entry));
      });
      table.appendChild(body);
      labelCells(table);
      wrap.appendChild(table);
      box.appendChild(wrap);
    }).catch(function (err) { flash(err.message, true); });
  }

  function entryRow(entry) {
    var row = el("tr", entry.reversedBy ? "reversed" : (entry.corrects ? "correction" : ""));
    row.appendChild(el("td", null, entry.seq));
    row.appendChild(el("td", null, entry.order));
    row.appendChild(el("td", null, entry.kind + (entry.corrects ? " (reverses " + entry.corrects + ")" : "")));
    row.appendChild(el("td", null, entry.on));
    row.appendChild(el("td", null, entry.postedOn));
    row.appendChild(el("td", null, entry.item || "—"));
    row.appendChild(el("td", "num", entry.qty ? qty(entry.qty) : "—"));
    row.appendChild(el("td", "num", entry.rate ? money(entry.rate) : "—"));
    row.appendChild(el("td", "num", entry.amount ? money(entry.amount) : "—"));
    row.appendChild(el("td", "num", entry.retention ? money(entry.retention) : "—"));
    row.appendChild(el("td", "wrap", entry.reason || entry.event || entry.note || entry.ref || ""));
    var actions = el("td");
    if (!entry.corrects && !entry.reversedBy) {
      var button = el("button", null, "Reverse");
      button.type = "button";
      button.addEventListener("click", function () { reverse(entry.seq); });
      actions.appendChild(button);
    } else if (entry.reversedBy) {
      actions.appendChild(el("span", "src", "reversed by " + entry.reversedBy));
    }
    row.appendChild(actions);
    return row;
  }

  function reverse(seq) {
    var reason = window.prompt("Why is line " + seq + " being reversed? The ledger keeps both the line and this reason.");
    if (reason === null) { return; }
    if (!reason.trim()) { flash("A correction must say why. Nothing was reversed.", true); return; }
    api("POST", "/api/reverse", { seq: seq, reason: reason }).then(function (correction) {
      flash("Line " + seq + " reversed by line " + correction.seq + ". Both are in the ledger.", false);
      loadEntries();
      loadBoard();
    }).catch(function (err) { flash(err.message, true); });
  }

  /* ---------- posting a line ---------- */

  function kindByCode(code) {
    var found = null;
    (state.kinds || []).forEach(function (kind) { if (kind.code === code) { found = kind; } });
    return found;
  }

  function syncEntryForm() {
    var kind = kindByCode($("e-kind").value);
    var order = orderByNumber($("e-order").value);
    var note = "";
    if (!kind) {
      $("e-kindnote").hidden = true;
    } else {
      switch (kind.code) {
        case "measure": note = "The rate below is fixed onto this line and never moves again. Quantity times that rate is the amount; you do not type the amount."; break;
        case "advance": note = "Cash given before the work is measured. It is not a payment for work and it will sit in the advance account until it is recovered."; break;
        case "recover": note = "Setting an advance already given against measured work. It cannot exceed what is outstanding."; break;
        case "payment": note = "Money paid for measured work. An advance belongs on the advance line, not here." +
          (state.settings.withholding.active ? " Withholding is on: the settlement statement says how much tax your figures come to. Post it as a deduction line first." : ""); break;
        case "deduct": note = "Tax withheld, material issued from the store, damage agreed. It must say what it is for."; break;
        case "retain-release": note = "Retention released. Name the event the work order said would release it."; break;
        case "retain-forfeit": note = "Retention the contractor will not receive. It leaves the held balance and never becomes payable — say why."; break;
        case "revise-rate": note = "A new rate from this date forward. Every measurement already taken keeps the rate it was measured at."; break;
        case "close": note = "No more work may be measured under this order. Retention outlives the closure, so a closed order is often not a settled one."; break;
      }
      $("e-kindnote").hidden = false;
      text($("e-kindnote"), note);
    }

    var isMeasure = kind && kind.code === "measure";
    var isRevise = kind && kind.code === "revise-rate";
    $("f-item").hidden = !(kind && kind.needsItem);
    $("f-qty").hidden = !isMeasure;
    $("f-amount").hidden = !(kind && kind.needsAmount);
    $("f-rate").hidden = !isRevise;
    $("f-event").hidden = !(kind && kind.needsEvent);
    $("f-reason").hidden = !isRevise;
    $("f-ref").hidden = !(kind && ["payment", "advance", "recover"].indexOf(kind.code) >= 0);
    $("f-note").hidden = !kind;
    text($("e-note-hint"), kind && kind.code === "deduct" ? "required: say what the deduction is for" : "optional");
    text($("e-amount-hint"), "in " + currency.minorName + " and rupees — two decimal places, never more");
    text($("e-amount-sym"), currency.symbol);

    if (kind && kind.needsItem && order) {
      fill($("e-item"), (order.items || []).map(function (item) {
        return { value: item.ref, label: item.ref + " — " + item.desc + " (" + item.unit + ")" };
      }), "— choose an item —");
    }
    syncRate();
  }

  function syncRate() {
    var kind = $("e-kind").value, order = $("e-order").value, item = $("e-item").value, on = $("e-on").value;
    var box = $("e-ratebox");
    if (kind !== "measure" || !order || !item) { box.hidden = true; return; }
    var path = "/api/rate?order=" + encodeURIComponent(order) + "&item=" + encodeURIComponent(item);
    if (on) { path += "&on=" + encodeURIComponent(on); }
    api("GET", path).then(function (payload) {
      box.hidden = false;
      text(box, "This measurement will be frozen at " + money(payload.rate) + " the " + payload.unit +
        " — " + payload.note + ". The order was issued at " + money(payload.issueRate) + ".");
      text($("e-qty-unit"), "in " + payload.unit);
    }).catch(function () { box.hidden = true; });
  }

  function postEntry(event) {
    event.preventDefault();
    var kind = kindByCode($("e-kind").value);
    if (!$("e-order").value) { flash("Choose a work order.", true); return; }
    if (!kind) { flash("Choose what kind of line this is.", true); return; }
    if (kind.needsItem && !$("e-item").value) { flash("Choose which item of the work order this is against.", true); return; }

    var body = { order: $("e-order").value, kind: kind.code, on: $("e-on").value };
    if (kind.needsItem) { body.item = $("e-item").value; }
    if (kind.code === "measure") { body.qty = $("e-qty").value.trim(); }
    if (kind.code === "revise-rate") { body.rate = $("e-rate").value.trim(); body.reason = $("e-reason").value; }
    if (kind.needsAmount) { body.amount = $("e-amount").value.trim(); }
    if (kind.needsEvent) { body.event = $("e-event").value; }
    if (!$("f-ref").hidden) { body.ref = $("e-ref").value; }
    if ($("e-note").value) { body.note = $("e-note").value; }

    api("POST", "/api/entry", body).then(function (saved) {
      flash("Line " + saved.seq + " posted" + (saved.amount ? " — " + money(saved.amount) : "") +
        ". It cannot be edited; a mistake is corrected by reversing it.", false);
      $("e-qty").value = ""; $("e-amount").value = ""; $("e-note").value = "";
      $("e-event").value = ""; $("e-reason").value = ""; $("e-ref").value = "";
      return refresh().then(loadEntries);
    }).catch(function (err) { flash(err.message, true); });
  }

  /* ---------- issuing a work order ---------- */

  function addItemRow() {
    var card = el("div", "item-card");
    var row = el("div", "item-row");

    var refField = el("div", "field");
    refField.appendChild(el("label", null, "Ref"));
    var ref = document.createElement("input");
    ref.type = "text"; ref.className = "i-ref"; ref.placeholder = "A"; ref.required = true;
    refField.appendChild(ref);
    row.appendChild(refField);

    var descField = el("div", "field");
    descField.appendChild(el("label", null, "Description of the work"));
    var desc = document.createElement("input");
    desc.type = "text"; desc.className = "i-desc"; desc.placeholder = "Shuttering to slab soffit"; desc.required = true;
    descField.appendChild(desc);
    row.appendChild(descField);
    card.appendChild(row);

    var quad = el("div", "quad");
    var unitField = el("div", "field");
    unitField.appendChild(el("label", null, "Unit"));
    var unit = document.createElement("select");
    unit.className = "i-unit";
    unit.setAttribute("aria-label", "Unit");
    fill(unit, (state.units || []).map(function (u) { return { value: u.code, label: u.label }; }), "— choose a unit —");
    unitField.appendChild(unit);
    quad.appendChild(unitField);

    var rateField = el("div", "field");
    rateField.appendChild(el("label", null, "Rate per unit"));
    var rate = document.createElement("input");
    rate.type = "text"; rate.className = "i-rate"; rate.inputMode = "decimal"; rate.placeholder = "240.50"; rate.required = true;
    rateField.appendChild(rate);
    quad.appendChild(rateField);

    var qtyField = el("div", "field");
    var qtyLabel = el("label", null, "Quantity ordered ");
    qtyLabel.appendChild(el("span", "hint", "blank if the order set none"));
    qtyField.appendChild(qtyLabel);
    var quantity = document.createElement("input");
    quantity.type = "text"; quantity.className = "i-qty"; quantity.inputMode = "decimal"; quantity.placeholder = "200";
    qtyField.appendChild(quantity);
    quad.appendChild(qtyField);

    card.appendChild(quad);
    $("order-items").appendChild(card);
  }

  function issueOrder(event) {
    event.preventDefault();
    if (!$("o-contractor").value) { flash("Choose the contractor this order is issued to.", true); return; }
    var retention = Math.round(parseFloat($("o-retention").value || "0") * 100);
    if (isNaN(retention) || retention < 0) { flash("The retention must be a percentage, or 0 for none.", true); return; }
    if (retention > 0 && !$("o-retention-event").value.trim()) {
      flash("Say what has to happen before the retention is released. Money held back with no stated event is money taken.", true);
      return;
    }

    var items = [], bad = null;
    document.querySelectorAll("#order-items .item-card").forEach(function (card) {
      var unit = card.querySelector(".i-unit").value;
      var ref = card.querySelector(".i-ref").value.trim();
      if (!ref && !card.querySelector(".i-desc").value.trim()) { return; }
      if (!unit) { bad = "Item " + (ref || "?") + " has no unit. A rate with no unit is the verbal agreement this tool replaces."; return; }
      items.push({
        ref: ref,
        desc: card.querySelector(".i-desc").value.trim(),
        unit: unit,
        rate: card.querySelector(".i-rate").value.trim(),
        qty: card.querySelector(".i-qty").value.trim() || "0"
      });
    });
    if (bad) { flash(bad, true); return; }
    if (!items.length) { flash("A work order needs at least one priced item.", true); return; }

    api("POST", "/api/order", {
      number: $("o-number").value,
      contractor: $("o-contractor").value,
      scope: $("o-scope").value,
      issuedOn: $("o-issued").value,
      retentionBps: retention,
      retentionEvent: $("o-retention-event").value,
      items: items
    }).then(function (saved) {
      flash("Work order " + saved.number + " issued. The rates on it are now the written record and cannot be edited.", false);
      $("order-form").reset();
      $("order-items").textContent = "";
      addItemRow();
      $("o-issued").value = state.today;
      return refresh();
    }).catch(function (err) { flash(err.message, true); });
  }

  /* ---------- contractors ---------- */

  function addContractor(event) {
    event.preventDefault();
    api("POST", "/api/contractor", {
      code: $("c-code").value, name: $("c-name").value, trade: $("c-trade").value,
      taxId: $("c-tax").value, phone: $("c-phone").value
    }).then(function (saved) {
      flash("Contractor " + saved.code + " added.", false);
      $("contractor-form").reset();
      return refresh();
    }).catch(function (err) { flash(err.message, true); });
  }

  function renderPeople() {
    var box = $("people");
    box.textContent = "";
    if (!state.contractors.length) {
      box.appendChild(el("p", "empty", "No contractor on the ledger yet."));
      return;
    }
    var wrap = el("div", "tablewrap");
    var table = el("table", "rows");
    var head = el("tr");
    ["Code", "Name", "Trade", "PAN / TIN on file", "Phone", "Added"].forEach(function (label) {
      head.appendChild(el("th", null, label));
    });
    table.appendChild(el("thead")).appendChild(head);
    var body = el("tbody");
    state.contractors.forEach(function (person) {
      var row = el("tr");
      row.appendChild(el("td", null, person.code));
      row.appendChild(el("td", "wrap", person.name));
      row.appendChild(el("td", null, person.trade || "—"));
      row.appendChild(el("td", null, person.taxId ? "yes" : "no"));
      row.appendChild(el("td", null, person.phone || "—"));
      row.appendChild(el("td", null, person.postedOn));
      body.appendChild(row);
    });
    table.appendChild(body);
    labelCells(table);
    wrap.appendChild(table);
    box.appendChild(wrap);
  }

  /* ---------- settings ---------- */

  function renderSettings() {
    var s = state.settings;
    $("s-builder").value = s.builder || "";
    $("s-site").value = s.site || "";
    $("s-writeup").value = s.writeUpDays;
    fill($("s-currency"), (state.currencies || []).map(function (c) { return { value: c.code, label: c.label }; }), null, s.currency);
    var w = s.withholding || {};
    $("w-active").checked = !!w.active;
    $("w-label").value = w.label || "";
    $("w-rate").value = w.basisPoints ? (w.basisPoints / 100) : "";
    $("w-per").value = w.perPaymentThreshold ? (w.perPaymentThreshold / 100).toFixed(2) : "";
    $("w-year").value = w.yearThreshold ? (w.yearThreshold / 100).toFixed(2) : "";
    $("w-source").value = w.source || "";
    $("w-confirmed").checked = !!w.confirmed;

    var hooks = $("hooks");
    hooks.textContent = "";
    hooks.appendChild(el("strong", null, "This tool ships no rate and no threshold. "));
    hooks.appendChild(document.createTextNode(
      "Two real provisions are named here so you know what to look up; neither carries a rate or a payment threshold, because those move. "));
    (state.withholdingHooks || []).forEach(function (hook) {
      hooks.appendChild(document.createElement("br"));
      hooks.appendChild(el("strong", null, hook.market + " — " + hook.label + ": "));
      hooks.appendChild(document.createTextNode(hook.provision + " " + hook.note));
    });
  }

  function useNewLabel() {
    renderSettings(); // saved figures only, not half-typed ones
    $("w-label").value = state.newLabel;
    saveSettings();
  }

  function saveSettings(event) {
    if (event) { event.preventDefault(); }
    var rate = Math.round(parseFloat($("w-rate").value || "0") * 100);
    if (isNaN(rate)) { rate = 0; }
    api("PUT", "/api/settings", {
      builder: $("s-builder").value,
      site: $("s-site").value,
      currency: $("s-currency").value,
      writeUpDays: parseInt($("s-writeup").value, 10) || 31,
      withholding: {
        active: $("w-active").checked,
        label: $("w-label").value,
        basisPoints: rate,
        perPaymentThreshold: ($("w-per").value || "0").trim(),
        yearThreshold: ($("w-year").value || "0").trim(),
        source: $("w-source").value,
        confirmed: $("w-confirmed").checked
      }
    }).then(function (payload) {
      state = payload;
      applyState();
      flash($("w-active").checked && !$("w-confirmed").checked
        ? "Saved. The rate is not confirmed, so every settlement statement is stamped DRAFT until it is."
        : "Settings saved.", false);
    }).catch(function (err) { flash(err.message, true); });
  }

  /* ---------- state ---------- */

  function refresh() {
    return api("GET", "/api/state").then(function (payload) {
      state = payload;
      applyState();
    });
  }

  function applyState() {
    $("lawnote").hidden = !state.labelNotice;
    text($("lawnote").firstElementChild, state.labelNotice);
    (state.currencies || []).forEach(function (c) { if (c.code === state.settings.currency) { currency = c; } });
    text($("data-file"), state.dataFile);
    var options = orderOptions();
    fill($("st-order"), options, "— choose a work order —");
    fill($("e-order"), options, "— choose a work order —");
    fill($("l-order"), options, "— every work order —");
    fill($("x-order"), options, "— every work order —");
    fill($("e-kind"), (state.kinds || []).map(function (k) { return { value: k.code, label: k.label }; }), "— choose —");
    fill($("o-contractor"), (state.contractors || []).map(function (c) {
      return { value: c.code, label: c.code + " — " + c.name + (c.trade ? " (" + c.trade + ")" : "") };
    }), "— choose a contractor —");
    if (!$("e-on").value) { $("e-on").value = state.today; }
    if (!$("o-issued").value) { $("o-issued").value = state.today; }
    renderPeople();
    renderSettings();
    syncEntryForm();
    loadBoard();
  }

  /* ---------- wiring ---------- */

  document.querySelectorAll(".tabs button").forEach(function (button) {
    button.addEventListener("click", function () { showTab(button.dataset.tab); });
  });
  $("st-order").addEventListener("change", loadStatement);
  $("st-asof").addEventListener("change", loadStatement);
  $("l-order").addEventListener("change", loadEntries);
  $("e-order").addEventListener("change", syncEntryForm);
  $("e-kind").addEventListener("change", syncEntryForm);
  $("e-item").addEventListener("change", syncRate);
  $("e-on").addEventListener("change", syncRate);
  $("entry-form").addEventListener("submit", postEntry);
  $("order-form").addEventListener("submit", issueOrder);
  $("contractor-form").addEventListener("submit", addContractor);
  $("settings-form").addEventListener("submit", saveSettings);
  $("new-label").addEventListener("click", useNewLabel);
  $("add-item").addEventListener("click", addItemRow);
  $("o-retention").addEventListener("input", function () {
    $("f-retention-event").hidden = !(parseFloat($("o-retention").value || "0") > 0);
  });
  $("x-order").addEventListener("change", function () {
    var order = $("x-order").value;
    $("x-ledger").href = order ? "/api/ledger.csv?order=" + encodeURIComponent(order) : "/api/ledger.csv";
    $("x-statement").href = order ? "/api/settlement.csv?order=" + encodeURIComponent(order) : "#";
  });

  refresh().then(function () {
    addItemRow();
  }).catch(function (err) {
    flash("Could not read the ledger: " + err.message, true);
  });
})();
