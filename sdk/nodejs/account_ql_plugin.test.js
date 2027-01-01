const test = require('node:test');
const assert = require('node:assert/strict');
const { builtinPaymentAuth, AccountQLPlugin, normalizeSchedules } = require('./account_ql_plugin');

test('builtinPaymentAuth keeps point price config and payment options', () => {
  const provider = builtinPaymentAuth({
    priceConfig: 'auth_price_per_month',
    pointsPerRMBConfig: 'auth_payment_points_per_rmb',
    timeoutConfig: 'auth_payment_timeout',
    methodsConfig: 'auth_payment_methods',
    methods: ['alipay']
  });
  assert.equal(provider.type, 'builtin_payment');
  assert.equal(provider.priceConfig, 'auth_price_per_month');
  assert.equal(provider.pointsPerRMBConfig, 'auth_payment_points_per_rmb');
  assert.equal(provider.timeoutConfig, 'auth_payment_timeout');
  assert.equal(provider.methodsConfig, 'auth_payment_methods');
  assert.deepEqual(provider.methods, ['alipay']);
});

function makePlugin(ql = {}, account = {}) {
  return new AccountQLPlugin({
    prefix: '测试',
    tableName: 'test_accounts',
    envName: 'TEST_COOKIE',
    ql: { script: 'task.js', ...ql },
    account
  });
}

function makeCtx(options = {}) {
  const calls = { replies: [], buttons: [], runQLScripts: [], listens: [], scheduledTasks: [], syncedSchedules: [] };
  const listens = [...(options.listens || [])];
  return {
    content: '测试一键运行',
    unionId: 'union-1',
    platform: 'test',
    userId: 'user-1',
    accounts: options.accounts || [],
    meta: (key) => (key === 'fake' && options.fake ? 'true' : ''),
    config: (_key, defaultValue) => defaultValue,
    reply: async (text) => calls.replies.push(text),
    sendButtons: async (text, buttons) => { calls.buttons.push({ text, buttons }); calls.replies.push(text); },
    listen: async (timeout) => {
      calls.listens.push(timeout);
      if (!listens.length) throw new Error('unexpected listen');
      return listens.shift();
    },
    runQLScript: async (payload) => {
      calls.runQLScripts.push(payload);
      return options.result || { status: 'success', task_id: 'task-1' };
    },
    listPlatformAdmins: async () => [{ platform: 'test', adapter_id: 'adapter-1', user_id: 'admin-1' }],
    setScheduledTask: async (payload) => {
      calls.scheduledTasks.push(payload);
      return payload;
    },
    syncScheduledTasks: async (taskKeys) => {
      calls.syncedSchedules.push(taskKeys);
      return taskKeys;
    },
    _request: async () => options.accounts || [],
    calls
  };
}

const accounts = [{ id: 1, account_name: '账号1', expires_at: '2999-01-01T00:00:00Z' }];

test('normalizeSchedules supports multiple run items', () => {
  const schedules = normalizeSchedules('云盘', {
    run: { taskKey: 'ydyp-exchange', content: '云盘一键抢兑' },
    runs: [{ taskKey: 'ydyp-default-run', cron: '13 8,15 * * *', content: '云盘一键运行' }]
  });
  assert.deepEqual(schedules.slice(0, 2).map((item) => item.taskKey), ['ydyp-exchange', 'ydyp-default-run']);
  assert.equal(schedules[0].content, '云盘一键抢兑');
  assert.equal(schedules[1].content, '云盘一键运行');
  assert.equal(schedules[1].cron, '13 8,15 * * *');
});

test('expiration day zero does not repeat after expiration', async () => {
  const account = {
    id: 1,
    account_name: '账号1',
    expires_at: new Date(Date.now() - 2 * 86400000).toISOString()
  };
  const plugin = makePlugin();
  const ctx = makeCtx({ accounts: [account] });
  ctx.sendMessage = async () => true;

  const result = await plugin.store(ctx).scanExpirations({
    notifyDays: [0],
    deleteAfterDays: -1
  });

  assert.equal(result.notified, 0);
  assert.equal(result.deleted, 0);
});

test('expiration cleanup does not notify and reports only rows actually deleted', async () => {
  const account = {
    id: 1,
    account_name: '账号1',
    created_at: new Date(Date.now() - 10 * 86400000).toISOString()
  };
  const plugin = makePlugin();
  const sent = [];
  const deleted = [];
  const ctx = makeCtx({ accounts: [account] });
  ctx._request = async (action) => {
    if (action.action === 'account_list') return [account];
    if (action.action === 'account_delete') {
      deleted.push(action.id);
      return { deleted: action.id === 1 ? 1 : 0 };
    }
    throw new Error(`unexpected action: ${action.action}`);
  };
  ctx.sendMessage = async (message) => { sent.push(message); };

  const result = await plugin.store(ctx).scanExpirations({
    notifyDays: [0],
    deleteAfterDays: 7
  });

  assert.equal(result.notified, 0);
  assert.equal(result.deleted, 1);
  assert.deepEqual(deleted, [1]);
  assert.equal(sent.length, 0);
});

test('manual CK and expiration checks reply with progress before completion', async () => {
  const plugin = makePlugin({}, { checkCk: async () => ({ valid: true }) });
  const ctx = makeCtx();
  ctx.isAdmin = () => true;

  await plugin.checkCk(ctx, plugin.helpers(ctx));
  await plugin.checkExpirations(ctx, plugin.helpers(ctx));

  assert.deepEqual(ctx.calls.replies, [
    '正在进行【测试】CK检测',
    '✅测试CK检测完成：账号 0 个，正常 0 个，失效 0 个，通知 0 个，异常 0 个。',
    '正在进行【测试】授权过期检测',
    '✅测试过期检测完成：账号 0 个，通知 0 个，删除 0 个，跳过 0 个。'
  ]);
});

test('ensureSchedules uses task count as default maxCount', async () => {
  const plugin = new AccountQLPlugin({
    prefix: '测试',
    tableName: 'test_accounts',
    envName: 'TEST_COOKIE',
    ql: { script: 'task.js' },
    schedules: {
      run: { taskKey: 'task-1', content: '测试一键抢兑' },
      runs: [{ taskKey: 'task-2', content: '测试一键运行' }],
      expireCheck: { taskKey: 'task-3', content: '测试过期检测' },
      ckCheck: { taskKey: 'task-4', content: '测试CK检测' }
    }
  });
  const ctx = makeCtx();
  await plugin.ensureSchedules(ctx);

  assert.equal(ctx.calls.scheduledTasks.length, 4);
  assert.deepEqual(new Set(ctx.calls.scheduledTasks.map((item) => item.maxCount)), new Set([4]));
  assert.deepEqual(ctx.calls.syncedSchedules, [['task-1', 'task-2', 'task-3', 'task-4']]);
});

test('fake scheduled run submits script task by default and skips afterRun', async () => {
  let called = false;
  const plugin = makePlugin({ afterRun: async () => { called = true; } });
  const ctx = makeCtx({ fake: true, result: { status: 'running', task_id: 'task-1' } });
  await plugin.runAccounts(ctx, accounts, 'all_authorized', '测试一键运行');

  assert.equal(ctx.calls.runQLScripts[0].wait, false);
  assert.equal(called, false);
  assert.match(ctx.calls.replies.at(-1), /任务已提交/);
});

test('waitScheduled true makes scheduled run wait and calls afterRun with helpers context', async () => {
  let hookArgs;
  const plugin = makePlugin({
    waitScheduled: true,
    afterRun: async (ctx, hookAccounts, result, helpers) => {
      hookArgs = { ctx, hookAccounts, result, helpers };
    }
  });
  const ctx = makeCtx({ fake: true });
  await plugin.runAccounts(ctx, accounts, 'all_authorized', '测试一键运行');

  assert.equal(ctx.calls.runQLScripts[0].wait, true);
  assert.equal(hookArgs.ctx, ctx);
  assert.equal(hookArgs.hookAccounts, accounts);
  assert.equal(hookArgs.result.status, 'success');
  assert.equal(hookArgs.helpers.runMode, 'all_authorized');
  assert.equal(hookArgs.helpers.run_mode, 'all_authorized');
  assert.equal(hookArgs.helpers.title, '测试一键运行');
  assert.equal(hookArgs.helpers.isScheduled, true);
  assert.equal(hookArgs.helpers.is_scheduled, true);
});

test('waitScheduled false keeps scheduled run fire-and-forget and skips afterRun', async () => {
  let called = false;
  const plugin = makePlugin({ waitScheduled: false, afterRun: async () => { called = true; } });
  const ctx = makeCtx({ fake: true, result: { status: 'running', task_id: 'task-2' } });
  await plugin.runAccounts(ctx, accounts, 'all_authorized', '测试一键运行');

  assert.equal(ctx.calls.runQLScripts[0].wait, false);
  assert.equal(called, false);
  assert.match(ctx.calls.replies.at(-1), /任务已提交/);
});

test('after_run snake case alias is supported', async () => {
  let called = false;
  const plugin = makePlugin({ waitScheduled: true, after_run: async () => { called = true; } });
  const ctx = makeCtx({ fake: true });
  await plugin.runAccounts(ctx, accounts, 'all_authorized', '测试一键运行');
  assert.equal(called, true);
});

test('afterRun errors are swallowed and final reply still executes', async () => {
  const plugin = makePlugin({ waitScheduled: true, afterRun: async () => { throw new Error('hook failed'); } });
  const ctx = makeCtx({ fake: true });
  await plugin.runAccounts(ctx, accounts, 'all_authorized', '测试一键运行');
  assert.match(ctx.calls.replies.at(-1), /运行完成/);
});

test('all authorized run skips post run account query reply and shows summary', async () => {
  const plugin = makePlugin({}, { query: async () => '账号详情' });
  const ctx = makeCtx();
  await plugin.runAccounts(ctx, accounts, 'all_authorized', '测试一键运行');
  assert.equal(ctx.calls.replies.some((reply) => String(reply).includes('运行后账号信息')), false);
  assert.match(ctx.calls.replies.at(-1), /✅测试生活运行完成！共运行1个账号，耗时\d+\.\d{3}秒/);
});

test('current user run keeps post run account query reply', async () => {
  const plugin = makePlugin({}, { query: async () => '账号详情' });
  const ctx = makeCtx();
  await plugin.runAccounts(ctx, accounts, 'current_user', '测试运行');
  assert.match(ctx.calls.replies[1], /运行后账号信息/);
  assert.match(ctx.calls.replies.at(-1), /账号详情/);
});

test('afterRun is not called for non all_authorized run modes', async () => {
  let called = false;
  const plugin = makePlugin({ waitScheduled: true, afterRun: async () => { called = true; } });
  const ctx = makeCtx({ fake: true });
  await plugin.runAccounts(ctx, accounts, 'single_account', '测试账号运行');
  assert.equal(called, false);
});

test('single account query skips account selection', async () => {
  const plugin = makePlugin({}, { query: async (account) => `详情：${account.account_name}` });
  const ctx = makeCtx({ accounts });
  await plugin.queryMine(ctx, plugin.helpers(ctx));

  assert.equal(ctx.calls.listens.length, 0);
  assert.match(ctx.calls.replies.at(-1), /详情：账号1/);
});

test('query account selection paginates every 20 accounts', async () => {
  const manyAccounts = Array.from({ length: 21 }, (_, index) => ({ id: index + 1, account_name: `账号${index + 1}` }));
  const plugin = makePlugin({}, { query: async (account) => `详情：${account.account_name}` });
  const ctx = makeCtx({ accounts: manyAccounts, listens: ['n', '21'] });
  ctx.platform = 'telegram';
  await plugin.queryMine(ctx, plugin.helpers(ctx));

  assert.match(ctx.calls.buttons[0].text, /\[20\] 账号20/);
  assert.doesNotMatch(ctx.calls.buttons[0].text, /\[21\] 账号21/);
  assert.match(ctx.calls.buttons[0].text, /第 1\/2 页/);
  assert.match(ctx.calls.buttons[1].text, /\[21\] 账号21/);
  assert.match(ctx.calls.replies.at(-1), /详情：账号21/);
});

test('Telegram query selection prompt sends buttons when supported', async () => {
  const plugin = makePlugin({}, { query: async () => '详情' });
  const ctx = makeCtx({ accounts: [{ id: 1, account_name: '账号1' }, { id: 2, account_name: '账号2' }], listens: ['0'] });
  ctx.platform = 'telegram';
  const sent = [];
  ctx.sendButtons = async (text, buttons) => {
    sent.push({ text, buttons });
  };
  await plugin.selectAccountsForQuery(ctx, ctx.accounts);
  assert.equal(sent.length, 1);
  assert.match(sent[0].text, /请输入要查询的账号/);
  assert.deepEqual(sent[0].buttons[0][0], { text: '[0] 全部查询', value: '0', user_id: 'user-1' });
});

test('QQ official query selection prompt sends restricted buttons when supported', async () => {
  const plugin = makePlugin({}, { query: async () => '详情' });
  const ctx = makeCtx({ accounts: [{ id: 1, account_name: '账号1' }, { id: 2, account_name: '账号2' }], listens: ['1'] });
  ctx.platform = 'qq_office';
  const sent = [];
  ctx.sendButtons = async (text, buttons) => {
    sent.push({ text, buttons });
  };
  await plugin.selectAccountsForQuery(ctx, ctx.accounts);
  assert.equal(sent.length, 1);
  assert.deepEqual(sent[0].buttons[1][0], { text: '[1] 账号1', value: '1', user_id: 'user-1' });
});

test('account management menu sends buttons with text fallback', async () => {
  const plugin = makePlugin();
  const ctx = makeCtx({ accounts, listens: ['q'] });
  await plugin.listAccounts(ctx, plugin.helpers(ctx));
  assert.equal(ctx.calls.buttons.length, 1);
  assert.match(ctx.calls.buttons[0].text, /回复序号可操作账号/);
  assert.deepEqual(ctx.calls.buttons[0].buttons[0][0], { text: '1. 账号1', value: '1' });
});

test('delete confirmation sends y cancel buttons', async () => {
  const plugin = makePlugin();
  const ctx = makeCtx({ accounts, listens: ['q'] });
  await plugin.deleteAccount(ctx, accounts[0]);
  assert.equal(ctx.calls.buttons.length, 1);
  assert.match(ctx.calls.buttons[0].text, /回复 y 确认/);
  assert.equal(ctx.calls.buttons[0].buttons[0][0].value, 'y');
  assert.match(ctx.calls.replies.at(-1), /已取消删除/);
});
