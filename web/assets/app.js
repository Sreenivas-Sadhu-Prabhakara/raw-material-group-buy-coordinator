/* Raw-Material Group-Buy Coordinator: the local interface.
 *
 * Every rule and every share is worked out by the Go package behind /api. This
 * file reads the answers and draws them; it computes no money itself.
 * Everything is built with createElement and textContent, never innerHTML: a
 * member's name is whatever was typed and goes into the page as text. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      }, function () { throw new Error("the tool returned " + response.status); });
    });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  // Plain editable text for numbers the server holds as integers.
  function qtyStr(milli) {
    var whole = Math.floor(milli / 1000), frac = milli % 1000;
    return frac ? whole + "." + String(frac + 1000).slice(1).replace(/0+$/, "") : String(whole);
  }
  function moneyStr(minor) { return Math.floor(minor / 100) + "." + String(minor % 100 + 100).slice(1); }
  function day(stamp) { return stamp ? stamp.split("T")[0] : ""; }

  /* ---------- state ---------- */

  var buys = [];
  var current = "";     // id of the buy on screen
  var view = null;      // its /api/buy payload
  var editingBuy = "";  // id being edited in the buy form, or "" for a new one
  var editingPledge = "";

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + button.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
  }
  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });
  Array.prototype.forEach.call(document.querySelectorAll("[data-print]"), function (b) {
    b.addEventListener("click", function () { window.print(); });
  });

  /* ---------- loading ---------- */

  function loadState() {
    return api("GET", "api/state").then(function (state) {
      byId("data-file").textContent = state.dataFile;
      buys = state.buys;
      if (!current && buys.length) current = buys[buys.length - 1].id;
      drawBuyList();
      return current ? loadBuy(current) : drawEmpty();
    });
  }

  function loadBuy(id) {
    return api("GET", "api/buy?id=" + encodeURIComponent(id)).then(function (v) { setView(v); });
  }

  function setView(v) {
    view = v;
    current = v.buy.id;
    for (var i = 0; i < buys.length; i++) if (buys[i].id === current) buys[i].status = v.buy.status;
    drawPicker();
    drawBuyForm();
    drawPledges();
    drawShares();
    drawTax();
    drawOrder();
  }

  function drawEmpty() {
    drawPicker();
    resetBuyForm();
    byId("threshold").textContent = "Open a group-buy first, under Group-buys.";
    byId("share-stamp").textContent = "No group-buy yet.";
    byId("credit").textContent = "No group-buy yet.";
    byId("order-status").textContent = "No group-buy yet.";
    byId("pickups").textContent = "No pickups yet.";
    clear(byId("pledge-table").tBodies[0]);
    byId("pledge-form").hidden = true;
    ["order-place", "buy-cancel", "cost-save", "cost-add"].forEach(function (b) { byId(b).disabled = true; });
  }

  /* ---------- the buy list and picker ---------- */

  function drawPicker() {
    var pick = byId("buy-pick");
    clear(pick);
    if (!buys.length) {
      var none = el("option", null, "No group-buy yet: open one below");
      none.value = "";
      pick.appendChild(none);
      return;
    }
    buys.forEach(function (b) {
      var o = el("option", null, b.material + " · " + (b.supplier || "supplier not named") + " · " + b.status);
      o.value = b.id;
      pick.appendChild(o);
    });
    pick.value = current;
  }
  byId("buy-pick").addEventListener("change", function () {
    if (!this.value) return;
    current = this.value;
    editingPledge = "";
    loadBuy(current).catch(fail);
  });

  function drawBuyList() {
    var host = byId("buy-list");
    clear(host);
    byId("buy-empty").hidden = buys.length > 0;
    buys.slice().reverse().forEach(function (b) {
      var card = el("div", "buycard" + (b.id === current ? " on" : ""));
      var head = el("p", "bhead");
      head.appendChild(el("strong", null, b.material));
      head.appendChild(el("span", "chip " + b.status, b.status));
      card.appendChild(head);
      card.appendChild(el("p", "bsub", (b.supplier || "supplier not named") + " · " + b.members + " members · " + b.total));
      card.appendChild(el("p", "bsub", b.headline));
      var open = el("button", "btn ghost small", "Work on this one");
      open.type = "button";
      open.addEventListener("click", function () { current = b.id; loadBuy(b.id).then(function () { drawBuyList(); show("pledges"); }).catch(fail); });
      card.appendChild(open);
      host.appendChild(card);
    });
  }

  /* ---------- the buy form ---------- */

  var tierIds = [0, 1, 2, 3];
  function resetBuyForm() {
    editingBuy = "";
    byId("buy-form").reset();
    byId("buy-form-title").textContent = "Open a new group-buy";
    byId("buy-save").textContent = "Open this group-buy";
    byId("buy-new").hidden = true;
    byId("b-market").disabled = false;
    byId("b-unit").disabled = false;
  }

  function drawBuyForm() {
    var b = view.buy;
    if (b.status !== "open") { resetBuyForm(); return; }
    editingBuy = b.id;
    byId("buy-form-title").textContent = "Change this group-buy: " + b.material;
    byId("buy-save").textContent = "Save changes";
    byId("buy-new").hidden = false;
    byId("b-market").value = b.market;
    byId("b-unit").value = b.unit;
    var locked = b.pledges.length > 0;
    byId("b-market").disabled = locked;
    byId("b-unit").disabled = locked;
    byId("b-material").value = b.material;
    byId("b-supplier").value = b.supplier;
    byId("b-coord").value = b.coordinator;
    byId("b-coordtax").value = b.coordinatorTaxId;
    byId("b-coordreg").checked = b.coordinatorRegistered;
    tierIds.forEach(function (i) {
      var t = b.quote.tiers[i];
      byId("t-q" + i).value = t ? qtyStr(t.minQty) : "";
      byId("t-p" + i).value = t ? moneyStr(t.unitPrice) : "";
    });
    byId("b-retail").value = b.quote.retailPrice ? moneyStr(b.quote.retailPrice) : "";
    byId("b-tax").value = b.quote.taxRateBP === null ? "" : qtyStr(b.quote.taxRateBP * 10);
    byId("b-by").value = b.pledgeBy;
    byId("b-pickups").value = b.pickups.join("\n");
  }

  byId("buy-new").addEventListener("click", function () { resetBuyForm(); byId("b-material").focus(); });

  byId("buy-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var body = {
      id: editingBuy,
      market: byId("b-market").value,
      unit: byId("b-unit").value,
      material: byId("b-material").value,
      supplier: byId("b-supplier").value,
      coordinator: byId("b-coord").value,
      coordinatorTaxId: byId("b-coordtax").value,
      coordinatorRegistered: byId("b-coordreg").checked,
      pledgeBy: byId("b-by").value,
      pickups: byId("b-pickups").value.split("\n"),
      tiers: tierIds.map(function (i) { return { minQty: byId("t-q" + i).value, unitPrice: byId("t-p" + i).value }; }),
      retailPrice: byId("b-retail").value,
      taxRate: byId("b-tax").value
    };
    var creating = !editingBuy;
    api("POST", "api/buy", body).then(function (v) {
      current = v.buy.id;
      return loadState().then(function () {
        if (creating) show("pledges"); // show() clears the message, so switch first
        flash(creating ? "Group-buy opened. Add the members' pledges next." : "Changes saved.", "ok");
      });
    }).catch(fail);
  });

  /* ---------- pledges ---------- */

  function warnList(host, items) {
    clear(host);
    (items || []).forEach(function (w) { host.appendChild(el("li", null, w)); });
    host.hidden = !items || !items.length;
  }

  function drawPledges() {
    var b = view.buy, t = view.threshold;
    var host = byId("threshold");
    clear(host);
    var box = el("div", "verdict " + (t.reached ? "yes" : "no"));
    box.appendChild(el("p", "k", "Pledged so far"));
    box.appendChild(el("p", "v", t.totalText + " from " + t.members + (t.members === 1 ? " member" : " members")));
    box.appendChild(el("p", "sub", t.headline));
    if (t.next) box.appendChild(el("p", "sub", t.next));
    if (t.fragile.length) box.appendChild(el("p", "sub", "If any one of these drops out, the total falls below the tier: " + t.fragile.join(", ") + "."));
    host.appendChild(box);
    var tiers = el("p", "hint", "Quote: " + (view.tiersText.join("; ") || "none") + ". Retail: " + view.retailText + ".");
    host.appendChild(tiers);
    host.appendChild(el("p", "hint", t.rule));
    warnList(byId("pledge-warnings"), view.warnings);

    var open = b.status === "open";
    byId("pledge-form").hidden = !open;
    byId("pledge-form-title").textContent = open ? (editingPledge ? "Change this pledge" : "Add a pledge")
      : "Pledges were frozen when the order was placed (" + b.status + ")";
    byId("p-unit").textContent = "in " + b.unit;
    var pick = byId("p-pickup"), was = pick.value;
    clear(pick);
    if (!b.pickups.length) {
      var none = el("option", null, "No pickup points on this buy");
      none.value = "";
      pick.appendChild(none);
    } else {
      var choose = el("option", null, "Choose a pickup point");
      choose.value = "";
      pick.appendChild(choose);
      b.pickups.forEach(function (p) { var o = el("option", null, p); o.value = p; pick.appendChild(o); });
    }
    pick.value = was;

    var body = byId("pledge-table").tBodies[0];
    clear(body);
    byId("pledge-empty").hidden = b.pledges.length > 0;
    b.pledges.forEach(function (p) {
      var tr = el("tr", p.withdrawn ? "gone" : null);
      cell(tr, "Member", p.member + (p.withdrawn ? " (withdrawn: not counted)" : ""));
      cell(tr, "Quantity", qtyStr(p.qty) + " " + b.unit, "num");
      cell(tr, "Pickup", p.pickup || "none");
      cell(tr, "Tax status", p.registered ? ("registered" + (p.taxId ? ", " + p.taxId : ", no number") + (p.ownInvoice ? ", own invoice" : ", on the pooled invoice")) : "not registered");
      cell(tr, "Pledged", day(p.pledgedAt) + (p.changedAt ? " (changed " + day(p.changedAt) + ")" : ""));
      var acts = el("td", "acts");
      acts.setAttribute("data-label", "");
      if (open && !p.withdrawn) {
        acts.appendChild(button("Change", function () { editPledge(p); }));
        acts.appendChild(button("Withdraw", function () { withdraw(p, true); }));
      } else if (open) {
        acts.appendChild(button("Restore", function () { withdraw(p, false); }));
      }
      tr.appendChild(acts);
      body.appendChild(tr);
    });
  }

  function cell(tr, label, text, cls) {
    var td = el("td", cls || null, text);
    td.setAttribute("data-label", label);
    tr.appendChild(td);
    return td;
  }
  function button(text, fn) {
    var b = el("button", null, text);
    b.type = "button";
    b.addEventListener("click", fn);
    return b;
  }

  function resetPledgeForm() {
    editingPledge = "";
    byId("pledge-form").reset();
    byId("pledge-save").textContent = "Add this pledge";
    byId("pledge-cancel").hidden = true;
    byId("pledge-form-title").textContent = "Add a pledge";
  }
  function editPledge(p) {
    editingPledge = p.id;
    byId("p-member").value = p.member;
    byId("p-qty").value = qtyStr(p.qty);
    byId("p-contact").value = p.contact;
    byId("p-pickup").value = p.pickup;
    byId("p-taxid").value = p.taxId;
    byId("p-reg").checked = p.registered;
    byId("p-own").checked = p.ownInvoice;
    byId("pledge-save").textContent = "Save this pledge";
    byId("pledge-cancel").hidden = false;
    byId("pledge-form-title").textContent = "Change " + p.member + "'s pledge";
    byId("p-member").focus();
  }
  byId("pledge-cancel").addEventListener("click", resetPledgeForm);

  byId("pledge-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var body = {
      buyId: current, id: editingPledge,
      member: byId("p-member").value, qty: byId("p-qty").value, contact: byId("p-contact").value,
      pickup: byId("p-pickup").value, taxId: byId("p-taxid").value,
      registered: byId("p-reg").checked, ownInvoice: byId("p-own").checked
    };
    api("PUT", "api/pledge", body).then(function (v) {
      var name = body.member;
      resetPledgeForm();
      setView(v);
      refreshList();
      flash("Pledge saved for " + name + ".", "ok");
      byId("p-member").focus();
    }).catch(fail);
  });

  function withdraw(p, on) {
    api("POST", "api/withdraw", { buyId: current, pledgeId: p.id, on: on }).then(function (v) {
      setView(v);
      refreshList();
      flash(p.member + (on ? " withdrawn: no longer counted." : " restored."), "ok");
    }).catch(fail);
  }

  function refreshList() {
    api("GET", "api/state").then(function (s) { buys = s.buys; drawBuyList(); drawPicker(); }).catch(fail);
  }

  /* ---------- shares ---------- */

  function drawShares() {
    var b = view.buy, tax = b.market === "PH" ? "VAT" : "GST";
    var stampEl = byId("share-stamp");
    byId("share-title").textContent = "Each member's share: " + b.material + (b.supplier ? " from " + b.supplier : "");
    stampEl.textContent = view.stamp;
    stampEl.className = "stamp " + view.stage;
    var table = byId("share-table");
    clear(table.tHead);
    clear(table.tBodies[0]);
    var labels = ["Member", "Quantity", "Goods", tax].concat(view.costLabels, ["Share", "Against retail"]);
    var hr = el("tr");
    labels.forEach(function (l, i) { hr.appendChild(el("th", i > 0 && i < labels.length - 1 ? "num" : null, l)); });
    table.tHead.appendChild(hr);
    view.shares.forEach(function (s) {
      var tr = el("tr", s.dearerThanRetail ? "dear" : null);
      cell(tr, "Member", s.member);
      var q = cell(tr, "Quantity", s.qtyText, "num");
      if (s.qtyNote) q.appendChild(el("span", "sub2", s.qtyNote));
      cell(tr, "Goods", s.goodsText, "num");
      cell(tr, tax, s.taxText, "num");
      s.costTexts.forEach(function (c, i) { cell(tr, view.costLabels[i], c, "num"); });
      cell(tr, "Share", s.totalText, "num strong");
      cell(tr, "Against retail", s.retail, s.dearerThanRetail ? "bad" : null);
      table.tBodies[0].appendChild(tr);
    });
    if (view.shares.length) {
      var tr = el("tr", "total");
      cell(tr, "Member", "Total");
      cell(tr, "Quantity", view.stage === "estimate" ? view.threshold.totalText : (view.receivedTotal + " " + b.unit), "num");
      cell(tr, "Goods", view.goodsTotal, "num");
      cell(tr, tax, view.taxTotal, "num");
      view.costTotals.forEach(function (c, i) { cell(tr, view.costLabels[i], c, "num"); });
      cell(tr, "Share", view.grandTotal, "num strong");
      cell(tr, "Against retail", "");
      table.tBodies[0].appendChild(tr);
    }
    if (view.splitRule) byId("share-rule").textContent = view.splitRule + (view.unitPrice ? " Price used: " + view.unitPrice + "." : "");
    warnList(byId("share-warnings"), view.warnings);
    byId("share-csv").href = "api/shares.csv?id=" + encodeURIComponent(current);
  }

  /* ---------- tax ---------- */

  function drawTax() {
    var host = byId("credit");
    clear(host);
    view.credit.forEach(function (n) {
      var box = el("div", "credit");
      box.appendChild(el("p", "what", n.who));
      box.appendChild(el("p", null, n.verdict));
      var rule = el("p", "where", "Rule: " + n.rule);
      host.appendChild(box);
      box.appendChild(rule);
      if (n.unverified) box.appendChild(el("p", "unverified", "Not settled by this tool: take a tax adviser's view."));
    });
    byId("inv-note").textContent = view.invoiceNote;
    byId("inv-idhead").textContent = view.buy.market === "PH" ? "TIN" : "GSTIN";
    var body = byId("inv-table").tBodies[0];
    clear(body);
    view.invoiceLines.forEach(function (l) {
      var tr = el("tr");
      cell(tr, "Bill to", l.billTo);
      cell(tr, view.buy.market === "PH" ? "TIN" : "GSTIN", l.taxId || "none recorded");
      cell(tr, "Quantity", l.qtyText, "num");
      cell(tr, "Unit price", l.priceText, "num");
      cell(tr, "Goods value", l.goodsText, "num");
      cell(tr, "Tax", l.taxText);
      cell(tr, "Members", l.members);
      body.appendChild(tr);
    });
    byId("inv-csv").href = "api/invoice-request.csv?id=" + encodeURIComponent(current);
  }

  /* ---------- order, delivery, pickup ---------- */

  function costRow(c) {
    var i = byId("cost-rows").children.length;
    var row = el("div", "costrow");
    function field(label, input) {
      var f = el("div", "field");
      var lab = el("label", null, label);
      lab.htmlFor = input.id;
      f.appendChild(lab);
      var w = el("div", "inp");
      w.appendChild(input);
      f.appendChild(w);
      row.appendChild(f);
    }
    var label = el("input"); label.type = "text"; label.id = "c-l" + i; label.value = c ? c.label : ""; label.placeholder = "Freight";
    var amount = el("input"); amount.type = "text"; amount.id = "c-a" + i; amount.inputMode = "decimal"; amount.value = c ? moneyStr(c.amount) : "";
    var split = el("select"); split.id = "c-s" + i;
    [["qty", "Split by quantity"], ["equal", "Split equally"]].forEach(function (o) { var opt = el("option", null, o[1]); opt.value = o[0]; split.appendChild(opt); });
    split.value = c ? c.split : "qty";
    field("Cost", label);
    field("Amount paid", amount);
    field("How it is split", split);
    byId("cost-rows").appendChild(row);
  }

  function drawOrder() {
    var b = view.buy;
    var host = byId("order-status");
    clear(host);
    var line = {
      open: view.canOrder ? "Open. The pledged total reaches a price tier, so the order can be placed. Placing it freezes the quote and the pledges." : "Open. The pledged total has not reached any of the supplier's price tiers yet, so the order cannot be placed.",
      ordered: "Ordered on " + day(b.orderedAt) + ". Enter the supplier's invoice and what each member received, then close the buy to make the shares final.",
      closed: "Closed on " + day(b.closedAt) + ". The shares are final. Handing over goods can still be ticked off below.",
      cancelled: "Cancelled on " + day(b.closedAt) + "."
    }[b.status];
    host.appendChild(el("p", "statusline", line));

    var editable = b.status === "open" || b.status === "ordered";
    clear(byId("cost-rows"));
    b.costs.forEach(costRow);
    if (!b.costs.length && editable) costRow(null);
    byId("cost-form").hidden = !editable;
    byId("cost-save").disabled = byId("cost-add").disabled = !editable;
    byId("order-place").disabled = !view.canOrder;
    byId("order-place").hidden = b.status !== "open";
    byId("buy-cancel").disabled = false;
    byId("buy-cancel").hidden = !(b.status === "open" || (b.status === "ordered" && !b.invoice));

    var delivering = b.status === "ordered" || b.status === "closed";
    byId("delivery-block").hidden = !delivering;
    if (delivering) {
      var inv = b.invoice;
      byId("d-unit").textContent = "in " + b.unit;
      byId("d-ref").value = inv ? inv.ref : "";
      byId("d-qty").value = inv ? qtyStr(inv.qty) : qtyStr(b.ordered.totalQty);
      byId("d-goods").value = inv ? moneyStr(inv.goods) : "";
      byId("d-tax").value = inv ? moneyStr(inv.tax) : "";
      var rows = byId("received-rows");
      clear(rows);
      b.pledges.filter(function (p) { return !p.withdrawn; }).forEach(function (p) {
        var f = el("div", "field");
        var lab = el("label", null, p.member + " received ");
        lab.htmlFor = "r-" + p.id;
        lab.appendChild(el("span", "hint", "pledged " + qtyStr(p.qty) + " " + b.unit));
        var input = el("input"); input.type = "text"; input.inputMode = "decimal"; input.id = "r-" + p.id;
        input.setAttribute("data-pledge", p.id);
        input.value = p.received === null ? "" : qtyStr(p.received);
        var w = el("div", "inp"); w.appendChild(input);
        f.appendChild(lab); f.appendChild(w);
        rows.appendChild(f);
      });
      var closed = b.status === "closed";
      Array.prototype.forEach.call(byId("delivery-form").querySelectorAll("input"), function (i) { i.disabled = closed; });
      byId("delivery-save").hidden = closed;
      byId("buy-close").hidden = closed;
      byId("buy-close").disabled = !view.canClose;
    }

    var pick = byId("pickups");
    clear(pick);
    if (!view.pickups.length) pick.appendChild(el("p", "empty", "Pickup lists appear once the pledged total reaches a price tier."));
    view.pickups.forEach(function (g) {
      var box = el("div", "pickup");
      box.appendChild(el("h4", null, g.point + " · " + g.qty + " · " + g.due));
      var list = el("ul", "picklist");
      g.rows.forEach(function (r) {
        var li = el("li");
        li.appendChild(el("span", "who", r.member));
        li.appendChild(el("span", "amt", r.qtyText + " · " + r.totalText));
        li.appendChild(el("span", "got", r.collected ? "collected " + r.collected : "not collected"));
        if (delivering) li.appendChild(button(r.collected ? "Undo" : "Mark collected", function () { collected(r, !r.collected); }));
        list.appendChild(li);
      });
      box.appendChild(list);
      pick.appendChild(box);
    });
    byId("pick-csv").href = "api/pickups.csv?id=" + encodeURIComponent(current);
  }

  byId("cost-add").addEventListener("click", function () { costRow(null); });
  byId("cost-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var costs = Array.prototype.map.call(byId("cost-rows").children, function (row) {
      var parts = row.querySelectorAll("input, select");
      return { label: parts[0].value, amount: parts[1].value, split: parts[2].value };
    });
    api("PUT", "api/costs", { buyId: current, costs: costs }).then(function (v) { setView(v); flash("Shared costs saved.", "ok"); }).catch(fail);
  });

  function action(path, question, done) {
    if (!window.confirm(question)) return;
    api("POST", path, { buyId: current }).then(function (v) { setView(v); refreshList(); flash(done, "ok"); }).catch(fail);
  }
  byId("order-place").addEventListener("click", function () {
    action("api/order", "Place the order at " + view.unitPrice + "? The quote and the pledges are frozen after this.", "Order placed. Enter the invoice when it arrives.");
  });
  byId("buy-cancel").addEventListener("click", function () { action("api/cancel", "Cancel this group-buy? It cannot be reopened.", "Group-buy cancelled."); });
  byId("buy-close").addEventListener("click", function () {
    action("api/close", "Close the buy? The shares become final and the invoice can no longer be changed.", "Buy closed. The shares are final.");
  });

  byId("delivery-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var received = {};
    Array.prototype.forEach.call(byId("received-rows").querySelectorAll("input"), function (i) { received[i.getAttribute("data-pledge")] = i.value; });
    api("PUT", "api/delivery", {
      buyId: current, ref: byId("d-ref").value, qty: byId("d-qty").value,
      goods: byId("d-goods").value, tax: byId("d-tax").value, received: received
    }).then(function (v) { setView(v); flash("Invoice and deliveries saved. The shares are now worked from the invoice.", "ok"); }).catch(fail);
  });

  function collected(row, on) {
    api("POST", "api/collected", { buyId: current, pledgeId: row.pledgeId, on: on }).then(function (v) {
      setView(v);
      flash(row.member + (on ? " marked as collected." : ": collection mark removed."), "ok");
    }).catch(fail);
  }

  loadState().catch(fail);
})();
