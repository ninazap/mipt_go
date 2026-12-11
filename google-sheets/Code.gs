/**
 * «Система аналитики личных трат» - интеграция Google Таблицы с HTTP API.
 *
 * Скрипт привязан к таблице (bound script): меню «Финансы» появляется при
 * открытии таблицы. Настройки подключения хранятся в PropertiesService
 * (API_BASE_URL, EMAIL, PASSWORD), JWT - в свойствах скрипта и перевыпускается
 * автоматически при истечении.
 *
 * Листы (создаются пунктом меню «Создать листы»):
 *   «Транзакции» - Дата | Сумма | Категория | Описание
 *   «Бюджеты» - Категория | Лимит | Период
 *   «Отчёт» - сводка по категориям и выполнение бюджетов
 *   «Лог» - результат каждой операции
 *   «Настройки» - период отчёта (ячейки B2 и B3)
 *
 * API: docs/api-contract.md, docs/openapi.yaml.
 */

// --- Ключи PropertiesService ---
var PROP_API_BASE_URL = 'API_BASE_URL';
var PROP_EMAIL = 'EMAIL';
var PROP_PASSWORD = 'PASSWORD';
var PROP_TOKEN = 'TOKEN';
var PROP_TOKEN_EXPIRES_AT = 'TOKEN_EXPIRES_AT';

// --- Имена листов ---
var SHEET_TRANSACTIONS = 'Транзакции';
var SHEET_BUDGETS = 'Бюджеты';
var SHEET_REPORT = 'Отчёт';
var SHEET_LOG = 'Лог';
var SHEET_SETTINGS = 'Настройки';

// --- Заголовки листов ---
var TRANSACTION_HEADERS = ['Дата', 'Сумма', 'Категория', 'Описание'];
var BUDGET_HEADERS = ['Категория', 'Лимит', 'Период'];
var LOG_HEADERS = ['Время', 'Действие', 'Сообщение'];

// Минимальный запас до истечения JWT, при котором выполняется перелогин.
var TOKEN_REFRESH_MARGIN_MS = 60 * 1000;

/**
 * Меню «Финансы» в Google Таблице.
 */
function onOpen() {
  SpreadsheetApp.getUi()
    .createMenu('Финансы')
    .addItem('1. Настройки подключения', 'showSettings')
    .addItem('2. Войти', 'login')
    .addSeparator()
    .addItem('Отправить транзакции', 'sendTransactions')
    .addItem('Отправить бюджеты', 'sendBudgets')
    .addItem('Импортировать CSV', 'importCsv')
    .addItem('Обновить отчёт', 'refreshReport')
    .addSeparator()
    .addItem('Создать листы', 'setupSheets')
    .addToUi();
}

/**
 * Создаёт недостающие листы, заголовки, примеры данных и настройки периода.
 * Существующие данные не изменяются.
 */
function setupSheets() {
  try {
    var spreadsheet = getSpreadsheet_();

    var transactions = ensureSheet_(SHEET_TRANSACTIONS);
    if (transactions.getLastRow() === 0) {
      transactions.appendRow(TRANSACTION_HEADERS);
      transactions.getRange(1, 1, 1, TRANSACTION_HEADERS.length).setFontWeight('bold');
      transactions.appendRow(['2026-10-05', 1000, 'Еда', 'Обед']);
      transactions.appendRow(['2026-10-06', 300, 'Транспорт', 'Метро']);
      transactions.appendRow(['2026-10-07', 1200, 'Развлечения', 'Кино']);
      transactions.setColumnWidth(1, 110);
      transactions.setColumnWidth(2, 100);
      transactions.setColumnWidth(3, 140);
      transactions.setColumnWidth(4, 220);
    }

    var budgets = ensureSheet_(SHEET_BUDGETS);
    if (budgets.getLastRow() === 0) {
      budgets.appendRow(BUDGET_HEADERS);
      budgets.getRange(1, 1, 1, BUDGET_HEADERS.length).setFontWeight('bold');
      budgets.appendRow(['Еда', 5000, 'month']);
      budgets.appendRow(['Транспорт', 2000, 'month']);
      budgets.setColumnWidth(1, 140);
      budgets.setColumnWidth(2, 100);
      budgets.setColumnWidth(3, 100);
    }

    var report = ensureSheet_(SHEET_REPORT);
    report.getRange(1, 1).setValue('Отчёт ещё не сформирован. Меню «Финансы» - «Обновить отчёт».');

    var log = ensureSheet_(SHEET_LOG);
    if (log.getLastRow() === 0) {
      log.appendRow(LOG_HEADERS);
      log.getRange(1, 1, 1, LOG_HEADERS.length).setFontWeight('bold');
      log.setColumnWidth(1, 160);
      log.setColumnWidth(2, 180);
      log.setColumnWidth(3, 500);
    }

    var settings = ensureSheet_(SHEET_SETTINGS);
    if (settings.getLastRow() === 0) {
      var period = defaultPeriod_();
      settings.appendRow(['Параметр', 'Значение']);
      settings.appendRow(['API_BASE_URL', '']);
      settings.appendRow(['EMAIL', '']);
      settings.appendRow(['Отчёт с', period.from]);
      settings.appendRow(['Отчёт по', period.to]);
      settings.appendRow(['Комментарий',
        'API_BASE_URL и EMAIL задаются в меню «Финансы» - «Настройки подключения». ' +
        'Период «Отчёт с/по» используется пунктом «Обновить отчёт».']);
      settings.getRange(1, 1, 1, 2).setFontWeight('bold');
      settings.setColumnWidth(1, 150);
      settings.setColumnWidth(2, 420);
    }
    updateSettingsPreview_();

    log_('Создать листы', 'Листы проверены и созданы при необходимости.');
    notify_('Листы готовы', 'Заполните «Настройки подключения», затем выполните «Войти».');
  } catch (err) {
    handleError_('Создать листы', err);
  }
}

/**
 * Ввод API_BASE_URL, EMAIL и PASSWORD в PropertiesService скрипта.
 */
function showSettings() {
  var ui = SpreadsheetApp.getUi();
  var props = PropertiesService.getScriptProperties();

  var response = ui.prompt('API_BASE_URL',
    'Публичный адрес Gateway, например https://demo.example.com (localhost недоступен из Apps Script)',
    ui.ButtonSet.OK_CANCEL);
  if (response.getSelectedButton() !== ui.Button.OK) { return; }
  var baseUrl = response.getResponseText().trim();
  if (!baseUrl) {
    ui.alert('Настройки', 'API_BASE_URL не может быть пустым.', ui.ButtonSet.OK);
    return;
  }

  response = ui.prompt('EMAIL', 'Email пользователя API (регистрация: POST /api/auth/register)',
    ui.ButtonSet.OK_CANCEL);
  if (response.getSelectedButton() !== ui.Button.OK) { return; }
  var email = response.getResponseText().trim();
  if (!email) {
    ui.alert('Настройки', 'EMAIL не может быть пустым.', ui.ButtonSet.OK);
    return;
  }

  response = ui.prompt('PASSWORD', 'Пароль пользователя API (не короче 8 символов)',
    ui.ButtonSet.OK_CANCEL);
  if (response.getSelectedButton() !== ui.Button.OK) { return; }
  var password = response.getResponseText();
  if (!password) {
    ui.alert('Настройки', 'PASSWORD не может быть пустым.', ui.ButtonSet.OK);
    return;
  }

  props.setProperty(PROP_API_BASE_URL, baseUrl);
  props.setProperty(PROP_EMAIL, email);
  props.setProperty(PROP_PASSWORD, password);
  clearToken_();
  updateSettingsPreview_();

  log_('Настройки', 'Сохранены API_BASE_URL и EMAIL. Токен сброшен.');
  ui.alert('Настройки сохранены',
    'Теперь выполните «Финансы» - «Войти». Пароль хранится в свойствах скрипта, ' +
    'доступ к ним есть у всех редакторов таблицы.', ui.ButtonSet.OK);
}

/**
 * Логин: POST /api/auth/login, сохранение токена и срока его действия.
 * Возвращает JWT.
 */
function login() {
  try {
    var token = authenticate_();
    var props = PropertiesService.getScriptProperties();
    var expiresAt = Number(props.getProperty(PROP_TOKEN_EXPIRES_AT));
    var expiresText = Utilities.formatDate(new Date(expiresAt),
      Session.getScriptTimeZone(), 'yyyy-MM-dd HH:mm:ss');
    log_('Вход', 'Токен получен, действует до ' + expiresText);
    notify_('Вход выполнен', 'JWT получен и действует до ' + expiresText + '.');
    return token;
  } catch (err) {
    handleError_('Вход', err);
    return null;
  }
}

/**
 * Возвращает действующий JWT, при необходимости перелогинивается.
 */
function ensureToken() {
  var props = PropertiesService.getScriptProperties();
  var token = props.getProperty(PROP_TOKEN);
  var expiresAt = Number(props.getProperty(PROP_TOKEN_EXPIRES_AT) || 0);
  if (token && expiresAt - Date.now() > TOKEN_REFRESH_MARGIN_MS) {
    return token;
  }
  return authenticate_();
}

/**
 * Отправляет строки листа «Транзакции» как POST /api/transactions построчно.
 */
function sendTransactions() {
  try {
    var sheet = requireSheet_(SHEET_TRANSACTIONS);
    var values = sheet.getDataRange().getValues();
    if (values.length < 2) {
      notify_('Транзакции', 'На листе «Транзакции» нет данных.');
      return;
    }

    var success = 0;
    var failed = 0;
    var skipped = 0;

    for (var i = 1; i < values.length; i++) {
      var row = values[i];
      if (isBlankRow_(row)) { skipped++; continue; }
      try {
        var transaction = {
          amount: parseAmount_(row[1]),
          category: String(row[2]).trim(),
          description: String(row[3]).trim(),
          date: toDateString_(row[0])
        };
        var result = apiRequest_('post', '/api/transactions', transaction);
        if (result.code === 201) {
          var created = parseJson_(result.text);
          success++;
          log_('Транзакция', 'Строка ' + (i + 1) + ': сохранена, id=' +
            (created && created.id !== undefined ? created.id : '?'));
        } else {
          failed++;
          log_('Ошибка транзакции', 'Строка ' + (i + 1) + ': HTTP ' + result.code + ' ' + result.text);
        }
      } catch (rowError) {
        failed++;
        log_('Ошибка транзакции', 'Строка ' + (i + 1) + ': ' + errorText_(rowError));
      }
    }

    var message = 'Сохранено: ' + success + ', ошибок: ' + failed +
      (skipped > 0 ? ', пустых строк: ' + skipped : '') + '.';
    log_('Итог отправки транзакций', message);
    notify_('Транзакции отправлены', message + '\nПодробности - на листе «Лог».');
  } catch (err) {
    handleError_('Отправка транзакций', err);
  }
}

/**
 * Отправляет строки листа «Бюджеты» как POST /api/budgets.
 */
function sendBudgets() {
  try {
    var sheet = requireSheet_(SHEET_BUDGETS);
    var values = sheet.getDataRange().getValues();
    if (values.length < 2) {
      notify_('Бюджеты', 'На листе «Бюджеты» нет данных.');
      return;
    }

    var success = 0;
    var failed = 0;
    var skipped = 0;

    for (var i = 1; i < values.length; i++) {
      var row = values[i];
      if (isBlankRow_(row)) { skipped++; continue; }
      try {
        var budget = {
          category: String(row[0]).trim(),
          limit: parseAmount_(row[1]),
          period: String(row[2]).trim() || 'month'
        };
        var result = apiRequest_('post', '/api/budgets', budget);
        if (result.code === 201) {
          success++;
          log_('Бюджет', 'Строка ' + (i + 1) + ': сохранён для категории «' + budget.category + '».');
        } else {
          failed++;
          log_('Ошибка бюджета', 'Строка ' + (i + 1) + ': HTTP ' + result.code + ' ' + result.text);
        }
      } catch (rowError) {
        failed++;
        log_('Ошибка бюджета', 'Строка ' + (i + 1) + ': ' + errorText_(rowError));
      }
    }

    var message = 'Сохранено: ' + success + ', ошибок: ' + failed +
      (skipped > 0 ? ', пустых строк: ' + skipped : '') + '.';
    log_('Итог отправки бюджетов', message);
    notify_('Бюджеты отправлены', message + '\nПодробности - на листе «Лог».');
  } catch (err) {
    handleError_('Отправка бюджетов', err);
  }
}

/**
 * GET /api/reports/summary за период из листа «Настройки» (B2 и B3).
 * Результат записывается на лист «Отчёт».
 */
function refreshReport() {
  try {
    var period = getReportPeriod_();
    var path = '/api/reports/summary?from=' + encodeURIComponent(period.from) +
      '&to=' + encodeURIComponent(period.to);
    var result = apiRequest_('get', path);
    if (result.code !== 200) {
      throw new Error('HTTP ' + result.code + ': ' + result.text);
    }
    var summary = parseJson_(result.text);
    if (!summary) {
      throw new Error('Не удалось разобрать JSON отчёта: ' + result.text);
    }

    var categories = [];
    var byCategory = summary.by_category || {};
    for (var category in byCategory) {
      if (Object.prototype.hasOwnProperty.call(byCategory, category)) {
        categories.push({ category: category, amount: Number(byCategory[category]) });
      }
    }
    categories.sort(function (left, right) { return right.amount - left.amount; });

    var percentByCategory = {};
    var budgets = summary.budgets || [];
    for (var b = 0; b < budgets.length; b++) {
      percentByCategory[budgets[b].category] = budgets[b].percent;
    }

    var rows = [];
    rows.push(['Период', period.from + ' - ' + period.to]);
    rows.push(['Итого', Number(summary.total_amount) || 0]);
    rows.push([]);
    rows.push(['Категория', 'Сумма', '% бюджета']);
    for (var c = 0; c < categories.length; c++) {
      var percent = percentByCategory[categories[c].category];
      rows.push([categories[c].category, categories[c].amount,
        percent === undefined ? '' : percent]);
    }
    rows.push([]);
    rows.push(['Выполнение бюджетов']);
    rows.push(['Категория', 'Лимит', 'Потрачено', '%']);
    for (var u = 0; u < budgets.length; u++) {
      rows.push([budgets[u].category, Number(budgets[u].limit) || 0,
        Number(budgets[u].spent) || 0, Number(budgets[u].percent) || 0]);
    }

    var sheet = ensureSheet_(SHEET_REPORT);
    sheet.clear();
    var width = 4;
    var matrix = [];
    for (var r = 0; r < rows.length; r++) {
      var rowValues = rows[r].slice(0);
      while (rowValues.length < width) { rowValues.push(''); }
      matrix.push(rowValues);
    }
    sheet.getRange(1, 1, matrix.length, width).setValues(matrix);

    sheet.getRange(1, 1, 2, 1).setFontWeight('bold');
    sheet.getRange(4, 1, 1, 3).setFontWeight('bold');
    sheet.getRange(2, 2, 1, 1).setNumberFormat('#,##0.00');
    if (categories.length > 0) {
      sheet.getRange(5, 2, categories.length, 1).setNumberFormat('#,##0.00');
      sheet.getRange(5, 3, categories.length, 1).setNumberFormat('0.00"%"');
    }
    var budgetHeaderRow = 7 + categories.length;
    sheet.getRange(6 + categories.length, 1, 1, 1).setFontWeight('bold');
    sheet.getRange(budgetHeaderRow, 1, 1, 4).setFontWeight('bold');
    if (budgets.length > 0) {
      sheet.getRange(budgetHeaderRow + 1, 2, budgets.length, 3).setNumberFormat('#,##0.00');
    }
    sheet.setColumnWidth(1, 180);
    sheet.setColumnWidth(2, 130);
    sheet.setColumnWidth(3, 130);
    sheet.setColumnWidth(4, 130);

    log_('Отчёт', 'Период ' + period.from + '..' + period.to +
      ': total_amount=' + summary.total_amount + ', категорий: ' + categories.length + '.');
    notify_('Отчёт обновлён', 'Период ' + period.from + ' - ' + period.to +
      ', итого: ' + summary.total_amount + '. Лист «Отчёт».');
  } catch (err) {
    handleError_('Отчёт', err);
  }
}

/**
 * Собирает CSV из листа «Транзакции» и отправляет его
 * POST /api/transactions/import (Content-Type: text/csv).
 */
function importCsv() {
  try {
    var sheet = requireSheet_(SHEET_TRANSACTIONS);
    var values = sheet.getDataRange().getValues();
    if (values.length < 2) {
      notify_('Импорт CSV', 'На листе «Транзакции» нет данных.');
      return;
    }

    var lines = ['date,amount,category,description'];
    var skipped = 0;
    for (var i = 1; i < values.length; i++) {
      var row = values[i];
      if (isBlankRow_(row)) { skipped++; continue; }
      try {
        lines.push([
          toDateString_(row[0]),
          String(parseAmount_(row[1])),
          csvField_(String(row[2]).trim()),
          csvField_(String(row[3]).trim())
        ].join(','));
      } catch (rowError) {
        skipped++;
        log_('Импорт CSV', 'Строка ' + (i + 1) + ' пропущена: ' + errorText_(rowError));
      }
    }
    if (lines.length < 2) {
      notify_('Импорт CSV', 'Нет строк для импорта.');
      return;
    }

    var csvText = lines.join('\r\n') + '\r\n';
    var result = apiRequest_('post', '/api/transactions/import', csvText, 'text/csv');
    if (result.code !== 200) {
      throw new Error('HTTP ' + result.code + ': ' + result.text);
    }
    var data = parseJson_(result.text) || {};
    var message = 'Импортировано: ' + data.imported + ', ошибок: ' + data.failed + '.';
    if (data.errors && data.errors.length) {
      var errorLines = [];
      for (var e = 0; e < data.errors.length; e++) {
        errorLines.push('строка ' + data.errors[e].line + ': ' + data.errors[e].message);
      }
      message += '\n' + errorLines.join('\n');
    }
    log_('Импорт CSV', message + (skipped > 0 ? ' Пропущено локально: ' + skipped + '.' : ''));
    notify_('Импорт CSV', message);
  } catch (err) {
    handleError_('Импорт CSV', err);
  }
}

// ============================================================================
// Внутренние функции
// ============================================================================

/**
 * Выполняет HTTP-запрос к API с JWT. При 401 один раз перелогинивается.
 * @return {{code: number, text: string}}
 */
function apiRequest_(method, path, payload, contentType) {
  var token = ensureToken();
  for (var attempt = 0; attempt < 2; attempt++) {
    var options = {
      method: method,
      muteHttpExceptions: true,
      headers: { Authorization: 'Bearer ' + token }
    };
    if (payload !== null && payload !== undefined) {
      options.contentType = contentType || 'application/json';
      options.payload = typeof payload === 'string' ? payload : JSON.stringify(payload);
    }
    var response = UrlFetchApp.fetch(apiBaseUrl_() + path, options);
    var code = response.getResponseCode();
    var text = response.getContentText();
    if (code === 401 && attempt === 0) {
      clearToken_();
      token = ensureToken();
      continue;
    }
    return { code: code, text: text };
  }
  throw new Error('Не удалось выполнить авторизованный запрос: ' + path);
}

/**
 * Логин без UI: POST /api/auth/login, сохраняет token и expires_at.
 * @return {string} JWT
 */
function authenticate_() {
  var props = PropertiesService.getScriptProperties();
  var email = props.getProperty(PROP_EMAIL);
  var password = props.getProperty(PROP_PASSWORD);
  if (!email || !password) {
    throw new Error('Не заданы EMAIL/PASSWORD. Меню «Финансы» - «Настройки подключения».');
  }

  var response = UrlFetchApp.fetch(apiBaseUrl_() + '/api/auth/login', {
    method: 'post',
    contentType: 'application/json',
    payload: JSON.stringify({ email: email, password: password }),
    muteHttpExceptions: true
  });
  var code = response.getResponseCode();
  var text = response.getContentText();
  if (code !== 200) {
    throw new Error('Не удалось войти: HTTP ' + code + '. ' + text);
  }
  var data = parseJson_(text);
  var expiresAt = data ? Date.parse(data.expires_at) : NaN;
  if (!data || !data.token || isNaN(expiresAt)) {
    throw new Error('Неожиданный ответ логина: ' + text);
  }
  props.setProperty(PROP_TOKEN, data.token);
  props.setProperty(PROP_TOKEN_EXPIRES_AT, String(expiresAt));
  return data.token;
}

function clearToken_() {
  var props = PropertiesService.getScriptProperties();
  props.deleteProperty(PROP_TOKEN);
  props.deleteProperty(PROP_TOKEN_EXPIRES_AT);
}

function apiBaseUrl_() {
  var baseUrl = PropertiesService.getScriptProperties().getProperty(PROP_API_BASE_URL);
  if (!baseUrl) {
    throw new Error('Не задан API_BASE_URL. Меню «Финансы» - «Настройки подключения».');
  }
  baseUrl = String(baseUrl).trim().replace(/\/+$/, '');
  if (baseUrl.indexOf('http://') !== 0 && baseUrl.indexOf('https://') !== 0) {
    throw new Error('API_BASE_URL должен начинаться с http:// или https://');
  }
  return baseUrl;
}

/**
 * Период отчёта из листа «Настройки»: строки с метками «Отчёт с» и «Отчёт по».
 * Пустые ячейки заменяются текущим месяцем.
 */
function getReportPeriod_() {
  var settings = requireSheet_(SHEET_SETTINGS);
  var fromRow = findSettingRow_(settings, 'Отчёт с');
  var toRow = findSettingRow_(settings, 'Отчёт по');
  var rawFrom = fromRow > 0 ? settings.getRange(fromRow, 2).getValue() : '';
  var rawTo = toRow > 0 ? settings.getRange(toRow, 2).getValue() : '';
  var defaults = defaultPeriod_();
  var from = rawFrom === '' || rawFrom === null ? defaults.from : toDateString_(rawFrom);
  var to = rawTo === '' || rawTo === null ? defaults.to : toDateString_(rawTo);
  return { from: from, to: to };
}

/**
 * Ищет строку настройки по метке в колонке A. Возвращает номер строки или 0.
 */
function findSettingRow_(sheet, label) {
  var lastRow = Math.max(sheet.getLastRow(), 1);
  var labels = sheet.getRange(1, 1, lastRow, 1).getValues();
  for (var i = 0; i < labels.length; i++) {
    if (String(labels[i][0]).trim().toLowerCase() === label.toLowerCase()) {
      return i + 1;
    }
  }
  return 0;
}

function defaultPeriod_() {
  var timezone = Session.getScriptTimeZone();
  var now = new Date();
  var first = new Date(now.getFullYear(), now.getMonth(), 1);
  var last = new Date(now.getFullYear(), now.getMonth() + 1, 0);
  return {
    from: Utilities.formatDate(first, timezone, 'yyyy-MM-dd'),
    to: Utilities.formatDate(last, timezone, 'yyyy-MM-dd')
  };
}

/**
 * Приводит значение ячейки к строке YYYY-MM-DD, понимает Date и DD.MM.YYYY.
 */
function toDateString_(value) {
  var timezone = Session.getScriptTimeZone();
  if (value instanceof Date && !isNaN(value.getTime())) {
    return Utilities.formatDate(value, timezone, 'yyyy-MM-dd');
  }
  var text = String(value).trim();
  var match = text.match(/^(\d{4})-(\d{2})-(\d{2})$/);
  if (match) { return text; }
  match = text.match(/^(\d{1,2})[.\/](\d{1,2})[.\/](\d{4})$/);
  if (match) {
    var date = new Date(Number(match[3]), Number(match[2]) - 1, Number(match[1]));
    return Utilities.formatDate(date, timezone, 'yyyy-MM-dd');
  }
  throw new Error('Неверная дата «' + text + '». Ожидается YYYY-MM-DD.');
}

/**
 * Разбирает сумму из числа или строки; запятая как десятичный разделитель.
 */
function parseAmount_(value) {
  if (value === '' || value === null || value === undefined) {
    throw new Error('Сумма не задана.');
  }
  var parsed;
  if (typeof value === 'number') {
    parsed = value;
  } else {
    parsed = Number(String(value).replace(/\s/g, '').replace(',', '.'));
  }
  if (!isFinite(parsed) || parsed <= 0) {
    throw new Error('Сумма должна быть больше нуля (получено: ' + value + ').');
  }
  return parsed;
}

function csvField_(value) {
  var text = String(value);
  if (/[",\r\n]/.test(text)) {
    return '"' + text.replace(/"/g, '""') + '"';
  }
  return text;
}

function isBlankRow_(row) {
  for (var i = 0; i < row.length; i++) {
    if (String(row[i]).trim() !== '') { return false; }
  }
  return true;
}

function parseJson_(text) {
  try {
    return JSON.parse(text);
  } catch (err) {
    return null;
  }
}

function getSpreadsheet_() {
  var spreadsheet = SpreadsheetApp.getActiveSpreadsheet();
  if (!spreadsheet) {
    throw new Error('Скрипт должен быть привязан к Google Таблице.');
  }
  return spreadsheet;
}

function ensureSheet_(name) {
  var spreadsheet = getSpreadsheet_();
  var sheet = spreadsheet.getSheetByName(name);
  if (!sheet) {
    sheet = spreadsheet.insertSheet(name);
  }
  return sheet;
}

function requireSheet_(name) {
  var sheet = getSpreadsheet_().getSheetByName(name);
  if (!sheet) {
    throw new Error('Нет листа «' + name + '». Выполните «Финансы» - «Создать листы».');
  }
  return sheet;
}

function updateSettingsPreview_() {
  try {
    var props = PropertiesService.getScriptProperties();
    var sheet = getSpreadsheet_().getSheetByName(SHEET_SETTINGS);
    if (!sheet) { return; }
    var baseUrlRow = findSettingRow_(sheet, 'API_BASE_URL');
    var emailRow = findSettingRow_(sheet, 'EMAIL');
    if (baseUrlRow > 0) {
      sheet.getRange(baseUrlRow, 2).setValue(props.getProperty(PROP_API_BASE_URL) || '');
    }
    if (emailRow > 0) {
      sheet.getRange(emailRow, 2).setValue(props.getProperty(PROP_EMAIL) || '');
    }
  } catch (err) {
    Logger.log('Не удалось обновить лист «Настройки»: ' + errorText_(err));
  }
}

function log_(action, message) {
  Logger.log(action + ': ' + message);
  try {
    var sheet = ensureSheet_(SHEET_LOG);
    if (sheet.getLastRow() === 0) {
      sheet.appendRow(LOG_HEADERS);
    }
    var timestamp = Utilities.formatDate(new Date(), Session.getScriptTimeZone(), 'yyyy-MM-dd HH:mm:ss');
    sheet.appendRow([timestamp, action, String(message)]);
  } catch (err) {
    Logger.log('Не удалось записать лог: ' + errorText_(err));
  }
}

function notify_(title, message) {
  try {
    SpreadsheetApp.getUi().alert(title, String(message), SpreadsheetApp.getUi().ButtonSet.OK);
  } catch (err) {
    Logger.log(title + ': ' + message);
  }
}

function handleError_(context, err) {
  var message = errorText_(err);
  Logger.log('ОШИБКА [' + context + ']: ' + message);
  try { log_(context + ': ошибка', message); } catch (logError) { /* игнорируем */ }
  notify_('Ошибка: ' + context, message);
}

function errorText_(err) {
  if (err && err.message) { return String(err.message); }
  return String(err);
}
