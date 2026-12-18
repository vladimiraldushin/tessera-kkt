"use strict";
const $ = (id) => document.getElementById(id);
const token = location.hash.slice(1) || sessionStorage.getItem("session");
history.replaceState(null, "", "/");
if (token) sessionStorage.setItem("session", token);
let state,
  bench,
  device,
  selected,
  waiting = false;
const title = {
  open: "Открытие смены",
  close: "Закрытие смены",
  sale: "Продажа",
  refund: "Возврат",
};
const rub = (n) =>
  (n / 100).toLocaleString("ru-RU", { style: "currency", currency: "RUB" });
const date = (e) => new Date(e.At).toLocaleString("ru-RU");
function node(tag, text, cls = "") {
  const el = document.createElement(tag);
  el.textContent = text;
  el.className = cls;
  return el;
}
function line(a, b, cls = "") {
  const el = node("div", "", "line " + cls);
  el.append(node("span", a), node("b", b));
  return el;
}
function btn(label, fn) {
  const el = node("button", label);
  el.onclick = fn;
  return el;
}
function field(name, value, amount = false) {
  const label = node("label", name),
    input = node("input", "");
  input.value = value;
  input.maxLength = amount ? 12 : 100;
  if (amount) input.inputMode = "decimal";
  label.append(input);
  return label;
}
function notify(text = "") {
  $("notice").textContent = text;
  $("notice").hidden = !text;
}
function view(id) {
  document.querySelectorAll("section").forEach((x) => (x.hidden = x.id !== id));
  document
    .querySelectorAll("nav button")
    .forEach((b) => b.classList.toggle("on", b.dataset.view === id));
}
document
  .querySelectorAll("nav button")
  .forEach((b) => (b.onclick = () => view(b.dataset.view)));
async function api(data) {
  const r = await fetch("/api", {
    method: "POST",
    headers: { "X-Session": token, "Content-Type": "application/json" },
    body: JSON.stringify(data),
  });
  if (!r.ok) throw Error("Сеанс завершён. Откройте программу заново.");
  const result = await r.json();
  if (result.Error) throw Error(result.Error);
  return result;
}
function amount(value) {
  const v = value.trim().replace(",", ".");
  if (!/^\d{1,7}(\.\d{1,2})?$/.test(v))
    throw Error("Укажите сумму в рублях с точностью до копейки.");
  const [n, f = ""] = v.split(".");
  return Number(n) * 100 + Number(f.padEnd(2, "0"));
}
function add(i = {}) {
  const row = node("div", "", "row");
  row.append(
    field("Услуга", i.Name || ""),
    field("Цена", i.Price ? i.Price / 100 : "", true),
    field("Скидка", (i.Discount || 0) / 100, true),
    btn("×", () => {
      row.remove();
      totals();
    }),
  );
  row.lastChild.setAttribute("aria-label", "Удалить услугу");
  $("rows").append(row);
  totals();
}
$("add").onclick = () => add();
$("rows").oninput = totals;
function items() {
  return [...$("rows").children].map((row) => {
    const [n, p, d] = row.querySelectorAll("input");
    const i = {
      Name: n.value.trim(),
      Price: amount(p.value),
      Discount: amount(d.value || "0"),
    };
    if (!i.Name || i.Price <= i.Discount)
      throw Error("Проверьте название, цену и скидку.");
    return i;
  });
}
function totals() {
  let price = 0,
    discount = 0,
    valid = false;
  try {
    const entries = items();
    for (const i of entries) {
      price += i.Price;
      discount += i.Discount;
    }
    valid = entries.length > 0;
  } catch {}
  $("totals").replaceChildren(
    line("Услуги", rub(price)),
    line("Скидка", rub(discount)),
    line("Итого", rub(price - discount), "big"),
  );
  $("sale").disabled = !valid || !state?.Shift || !!state.Pending || waiting;
}
$("upload").onchange = async (e) => {
  try {
    const f = e.target.files[0];
    if (!f || f.size > 65536) throw Error();
    const list = JSON.parse(await f.text()).Items;
    if (
      !Array.isArray(list) ||
      !list.length ||
      list.length > 60 ||
      !list.every(
        (i) =>
          typeof i.Name === "string" &&
          i.Name.trim() &&
          i.Name.length <= 100 &&
          Number.isSafeInteger(i.Price) &&
          i.Price <= 100000000 &&
          Number.isSafeInteger(i.Discount ?? 0) &&
          (i.Discount ?? 0) >= 0 &&
          i.Price > (i.Discount ?? 0),
      )
    )
      throw Error();
    $("rows").replaceChildren();
    list.forEach(add);
    notify("Услуги загружены. Проверьте цены и способ оплаты.");
  } catch {
    notify("Не удалось загрузить позиции. Проверьте формат файла.");
  }
  e.target.value = "";
};
function show(e) {
  selected = e.Seq;
  const d = $("detail");
  d.replaceChildren(
    node("h2", title[e.Op] + " № " + e.Seq),
    node("p", date(e) + " · Смена № " + e.Shift),
  );
  d.append(
    node(
      "b",
      bench
        ? "Стенд ККТ · документ " + (e.Doc || "не подтверждён")
        : "Учебный документ · без фискализации",
    ),
  );
  if (e.Status === "pending") {
    d.append(node("p", "Требуется сверка. Код операции " + e.ID));
    return;
  }
  if (e.Sale) d.append(node("p", "По чеку № " + e.Sale));
  for (const i of e.Items || []) {
    if (!i.Price) continue;
    d.append(line(i.Name, rub(i.Price - i.Discount)));
    if (i.Discount)
      d.append(
        node(
          "div",
          "Цена " + rub(i.Price) + " · скидка " + rub(i.Discount),
          "small",
        ),
      );
  }
  if (e.Total)
    d.append(line(e.Card ? "Картой" : "Наличными", rub(e.Total), "big"));
  d.append(btn("Печать копии", () => window.print()));
  if (e.Op === "sale") {
    const left = state.Remaining[e.Seq];
    if (left.every((v) => v === 0)) {
      d.append(node("p", "Возвращена вся сумма"));
      return;
    }
    d.append(
      node("hr", ""),
      line("Доступно к возврату", rub(left.reduce((a, b) => a + b, 0))),
    );
    if (!state.Shift || state.Pending) return;
    const fields = left.map((v, k) => {
      const l = field(e.Items[k].Name + " · до " + rub(v), "0", true);
      if (v) d.append(l);
      return l.lastChild;
    });
    d.append(
      btn("Весь остаток", () =>
        left.forEach((v, i) => (fields[i].value = (v / 100).toFixed(2))),
      ),
    );
    d.append(
      btn("Оформить возврат", () => {
        try {
          const amounts = fields.map((f) => amount(f.value || "0")),
            total = amounts.reduce((a, b) => a + b, 0);
          if (!total || amounts.some((v, k) => v > left[k]))
            throw Error("Сверьте сумму возврата с остатком по каждой услуге.");
          confirmOp(
            { Op: "refund", Sale: e.Seq, Amounts: amounts },
            "Вернуть " + rub(total) + " по чеку № " + e.Seq + "?",
          );
        } catch (err) {
          notify(err.message);
        }
      }),
    );
  }
}
function render() {
  const summary = $("summary");
  $("mode").textContent = bench
    ? "Устройство № " + device + " · Команды на кассу"
    : !$("orders").hidden
      ? "Эвотор · внешние заказы включены"
      : "Учебный режим · без фискализации";
  $("mode").className = bench || !$("orders").hidden ? "live" : "";
  const shift = state.Shift;
  summary.replaceChildren(
    line(
      shift ? "Открыта смена № " + shift : "Смена закрыта",
      (shift ? "В смене" : "За последнюю смену") +
        " · " +
        rub(state.Cash + state.Card),
    ),
  );
  summary.append(
    line("Наличные " + rub(state.Cash), "Карта " + rub(state.Card), "small"),
  );
  if (state.Pending) {
    summary.append(
      node(
        "p",
        "Результат операции неизвестен. До сверки касса заблокирована.",
      ),
      btn("Проверить результат", () => refresh({ Op: "reconcile" })),
    );
  } else {
    const label = shift ? "Закрыть смену" : "Открыть смену";
    summary.append(
      btn(label, () =>
        confirmOp({ Op: shift ? "close" : "open" }, label + "?"),
      ),
    );
  }
  const events = $("events");
  events.replaceChildren();
  const list = state.Events || [];
  if (!list.length)
    events.append(node("p", "Здесь появятся смены, продажи и возвраты."));
  for (const e of [...list].reverse()) {
    const b = btn(
      title[e.Op] + " № " + e.Seq + (e.Total ? " · " + rub(e.Total) : ""),
      () => {
        selected = e.Seq;
        render();
      },
    );
    b.className = "event" + (selected === e.Seq ? " active" : "");
    b.append(node("span", date(e), "small"));
    events.append(b);
  }
  if (selected && list[selected - 1]) show(list[selected - 1]);
  totals();
}
async function refresh(req = { Op: "read" }) {
  if (waiting) return;
  waiting = true;
  notify("Проверяем журнал…");
  totals();
  try {
    const res = await api(req);
    state = res.State;
    $("orders").hidden = !res.Orders;
    bench = res.Bench;
    device = res.Device;
    if (req.Op !== "read") {
      selected = state.Events.length;
      if (
        req.Op === "sale" ||
        (req.Op === "reconcile" && state.Events.at(-1).Op === "sale")
      ) {
        $("rows").replaceChildren();
        add();
      }
      if (req.Op !== "open") view("history");
    }
    notify();
  } catch (err) {
    notify(err.message || "Связь прервалась. Обновите журнал.");
    try {
      const res = await api({ Op: "read" });
      state = res.State;
      $("orders").hidden = !res.Orders;
      bench = res.Bench;
      device = res.Device;
    } catch {
      state = null;
      $("summary").replaceChildren(btn("Обновить журнал", () => refresh()));
      $("detail").replaceChildren();
      $("events").replaceChildren();
    }
  } finally {
    waiting = false;
    if (state) render();
    totals();
  }
}
function confirmOp(req, label) {
  if (waiting || !state) return;
  req.Revision = (state.Events || []).length;
  $("question").textContent = label;
  $("description").textContent = bench
    ? "Внимание! Команда поступит на ККТ № " +
      device +
      ". Только для учебного оборудования. Для подтверждения введите заводской номер."
    : "Операция сохранится только в учебном журнале.";
  $("serial").hidden = !bench;
  $("serial").value = "";
  $("yes").onclick = () => {
    $("confirm").close();
    req.Confirm = $("serial").value;
    refresh(req);
  };
  $("confirm").showModal();
}
$("cancel").onclick = () => $("confirm").close();
$("sale").onclick = () => {
  try {
    const list = items();
    confirmOp(
      { Op: "sale", Items: list, Card: $("pay").selectedIndex === 1 },
      "Оформить чек на " +
        rub(list.reduce((sum, i) => sum + i.Price - i.Discount, 0)) +
        "?",
    );
  } catch (e) {
    notify(e.message);
  }
};
for (const id of ["detect", "identify", "list", "evotor"]) {
  $(id).onclick = async () => {
    const out = $("output");
    const request = { Op: id };
    if (id === "evotor") {
      request.Token = $("token").value;
      $("token").value = "";
    }
    if (id === "identify") request.Address = $("address").value;
    $("devices")
      .querySelectorAll("button")
      .forEach((b) => (b.disabled = true));
    out.hidden = false;
    out.textContent = "Проверяем подключение…";
    out.scrollIntoView({ block: "nearest" });
    try {
      out.textContent = (await api(request)).Result;
    } catch (e) {
      out.textContent = e.message;
    } finally {
      $("devices")
        .querySelectorAll("button")
        .forEach((b) => (b.disabled = false));
    }
  };
}
add();
refresh();

$("sendOrder").onclick = async () => {
  const b = $("sendOrder");
  try {
    const list = items();
    if (!list.length) throw Error("Сначала добавьте услуги.");
    const order = {
      Number: $("number").value,
      Android: $("android").value,
      Device: $("terminal").value,
      Email: $("email").value,
      VAT: $("vat").value,
    };
    if (
      !window.confirm(
        "Отправить заказ " +
          order.Number +
          " на " +
          rub(list.reduce((s, i) => s + i.Price - i.Discount, 0)) +
          " на терминал " +
          order.Device +
          " через Эвотор?",
      )
    )
      return;
    b.disabled = true;
    const secret = $("bearer").value;
    $("bearer").value = "";
    const result = await api({
      Op: "order",
      Items: list,
      Card: $("pay").selectedIndex === 1,
      Order: order,
      Token: secret,
    });
    notify(result.Result);
    $("rows").replaceChildren();
    add();
    $("number").value = "";
    $("email").value = "";
  } catch (e) {
    notify(e.message);
  } finally {
    b.disabled = false;
    window.scrollTo(0, 0);
  }
};
