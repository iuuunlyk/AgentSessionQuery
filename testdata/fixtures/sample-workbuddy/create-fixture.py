# 生成 sample-workbuddy 测试样例数据库（workbuddy.db 的 sessions 表最小可复现集），
# 以及配套的 projects/ transcript 样例（标题三级回退与 token 解析用）。
#
# 自包含设计（重要）：引擎解析 projects 根的顺序为「<db 所在目录>/projects」→「$HOME/.workbuddy/projects」。
# 本目录一旦存在 projects/，回退分支即不生效，fixture 用例便不再混入用户真实会话——故必须随库生成。
#
# 修改 DB 解析规则时优先扩展本脚本并重新生成，不要依赖用户实际历史。
import sqlite3, json, os, shutil

here = os.path.dirname(os.path.abspath(__file__))
db = os.path.join(here, 'workbuddy.db')
if os.path.exists(db):
    os.remove(db)

con = sqlite3.connect(db)
cur = con.cursor()
cur.execute("""
CREATE TABLE sessions (
    id TEXT PRIMARY KEY,
    cwd TEXT,
    user_id TEXT,
    title TEXT,
    custom_title TEXT,
    status TEXT,
    created_at INTEGER,
    updated_at INTEGER,
    deleted_at INTEGER,
    is_playground INTEGER,
    source_mode TEXT,
    is_background_automation INTEGER,
    model TEXT,
    expert_id TEXT,
    expert_locale TEXT,
    expert_runtime_identity TEXT,
    last_activity_at INTEGER,
    expert_marketplace TEXT,
    permission_mode TEXT,
    use_sandbox_cli INTEGER,
    mode TEXT,
    project_id TEXT
)
""")

rows = [
    # 空间会话：custom_title 优先于 title
    ('11111111-1111-1111-1111-111111111111', r'C:\Work\Alpha', None, 'Alpha 自动标题', 'Alpha 任务（改名）',
     'completed', 1785000000000, 1785000180000, None, 0, 'local', None, 'hy3',
     None, None, None, 1785000180000, None, 'default', 0, 'interactive', None),
    # 空间会话：无 custom_title，回退 title；中文路径
    ('22222222-2222-2222-2222-222222222222', r'D:\Demo\项目协作', None, 'Beta 中文标题', None,
     'completed', 1785100000000, 1785100060000, None, 0, 'local', None, 'custom-local:k3-256k',
     None, None, None, 1785100060000, None, 'default', 0, 'interactive', None),
    # 任务会话：is_playground=1（WorkBuddy 沙盒目录）
    ('33333333-3333-3333-3333-333333333333', r'C:\Users\demo\WorkBuddy\2026-08-01-10-00-00', None, '沙盒任务', None,
     'completed', 1784900000000, 1784900060000, None, 1, 'local', None, 'hy3',
     None, None, None, 1784900060000, None, 'default', 0, 'interactive', None),
    # working 父会话：无 title / 无 usage 行；其 subagents/agent-003 用于校验
    # 子智能体状态派生「父 working 且无 Agent 结果 → working」
    ('88888888-8888-8888-8888-888888888888', r'C:\Work\Zeta', None, None, None,
     'working', 1786000000000, 1786000005000, None, 0, 'local', None, 'hy3',
     None, None, None, 1786000005000, None, 'default', 0, 'interactive', None),
    # 标题含「歧义宽度」字符（带圈数字 ①②）的会话：这类字符在现代终端按 1 格渲染，
    # 若列宽计算按 2 格计，该行的 Model 及后续列会相对其他行左移（列错位）。
    # 本行专用于校验排版层把 A 类字符按单宽计。
    ('aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa', r'C:\Work\Eta2', None, '带圈编号①②的标题', None,
     'completed', 1784500000000, 1784500060000, None, 0, 'local', None, 'hy3',
     None, None, None, 1784500060000, None, 'default', 0, 'interactive', None),
    # 软删除会话：必须被过滤
    ('44444444-4444-4444-4444-444444444444', r'C:\Work\Deleted', None, '已删除会话', None,
     'deleted', 1785200000000, 1785200060000, 1785200060000, 0, 'local', None, 'hy3',
     None, None, None, 1785200060000, None, 'default', 0, 'interactive', None),
    # ── 以下三条 + 上述 1111/2222 用于校验标题三级回退的各层命中 ──
    # 5555：无 custom_title、无 DB title，transcript 无 ai-title，仅首条真实用户消息
    #       → 命中「首条真实用户消息」层（并验证 system-reminder 内部标签被剥离 + 截 42 字）
    ('55555555-5555-5555-5555-555555555555', r'C:\Work\Gamma', None, None, None,
     'completed', 1784300000000, 1784300060000, None, 0, 'local', None, 'hy3',
     None, None, None, 1784300060000, None, 'default', 0, 'interactive', None),
    # 6666：无 custom_title、无 DB title、无 transcript → 兜底 '(无标题会话)'
    ('66666666-6666-6666-6666-666666666666', r'C:\Work\Delta', None, None, None,
     'completed', 1784200000000, 1784200060000, None, 0, 'local', None, 'hy3',
     None, None, None, 1784200060000, None, 'default', 0, 'interactive', None),
    # 7777：无 custom_title，DB title 与 transcript aiTitle 同时存在 → aiTitle 胜出（验证二级高于三级）
    ('77777777-7777-7777-7777-777777777777', r'C:\Work\Epsilon', None, 'DB 标题 C（应被 aiTitle 覆盖）', None,
     'completed', 1784100000000, 1784100060000, None, 0, 'local', None, 'hy3',
     None, None, None, 1784100060000, None, 'default', 0, 'interactive', None),
    # 轮次/请求计数专测：两条用户提问（plain + <user_query> 包裹）+ 三条带 usage 的 assistant
    # → 预期 Requests=3、Turns=2（验证轮次边界判定：两次提问切分两轮，同轮内多请求合并计数）
    ('bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb', r'C:\Work\Theta', None, '轮次计数专测', None,
     'completed', 1784400000000, 1784400060000, None, 0, 'local', None, 'hy3',
     None, None, None, 1784400060000, None, 'default', 0, 'interactive', None),
]
cur.executemany('INSERT INTO sessions VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)', rows)

# v1.0.5 的 pyCode 对 sessions 做了 LEFT JOIN session_usage（取 used 作为无 transcript 时的 token 兜底）。
# 必须建表，否则 SQLite 报「no such table」导致整条查询失败、返回 0 会话。
# Credits 列（积分消耗）自 feat-workbuddy-credits 起消费 credit_json，fixture 对齐真实五列 schema。
cur.execute("""
CREATE TABLE session_usage (
    session_id TEXT,
    used INTEGER,
    size INTEGER,
    updated_at INTEGER,
    credit_json TEXT
)
""")
usage_rows = [
    # 会话 1：有积分数据（两个请求键，合计 42.5，二进制精确可表示，便于测试断言）
    ('11111111-1111-1111-1111-111111111111', 123456, 192000, 1785000180000,
     '{"' + 'a' * 32 + '": 30.0, "' + 'b' * 32 + '": 12.5}'),
    # 会话 2：credit_json 为 NULL → 无积分数据，渲染为 '-'
    ('22222222-2222-2222-2222-222222222222', 67890, 192000, 1785100060000, None),
    # 会话 3：credit_json 为空字典 → 无积分数据，渲染为 '-'
    ('33333333-3333-3333-3333-333333333333', 54321, 168000, 1784900060000, '{}'),
]
cur.executemany('INSERT INTO session_usage VALUES (?,?,?,?,?)', usage_rows)
con.commit()
con.close()
print('fixture db created:', db)

# ── projects/ transcript 样例 ───────────────────────────────────────────────
# 引擎以「<db 所在目录>/projects」为 transcript 根；本目录存在即切断对
# $HOME/.workbuddy/projects 的回退，使 fixture 用例完全自包含。
#
# 覆盖用例：
#   1111（有 custom_title）        → transcript 带 aiTitle，用于验证一级高于二级
#   7777（有 DB title，无自定义名）→ transcript 带 aiTitle，用于验证二级高于三级
#   5555（无任何现成标题）         → transcript 仅含 system-reminder 包裹的用户消息，
#                                   用于验证内部标签剥离 + 截 42 字
#   2222 / 3333 / 6666            → 不生成 transcript（分别验证三级回退与兜底）
project_dir = os.path.join(here, 'projects')
if os.path.isdir(project_dir):
    shutil.rmtree(project_dir)
os.makedirs(project_dir)

# 用于验证截断的用户消息：真实 WorkBuddy 的 role=user 内容一律以 <system-reminder> 前缀开头，
# 引擎必须先剥离该块才能取到正文。正文共 48 字符，预期取前 42 字符。
LEVEL4_BODY = 'PREFIX_ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_TAIL'
LEVEL4_EXPECTED = 'PREFIX_ABCDEFGHIJKLMNOPQRSTUVWXYZ012345678'
assert LEVEL4_BODY[:42] == LEVEL4_EXPECTED, 'LEVEL4 预期值需与截断口径一致'

transcripts = {
    '11111111-1111-1111-1111-111111111111': [
        {'timestamp': 1785000000000, 'type': 'message', 'role': 'user',
         'content': [{'type': 'input_text',
                      'text': '<system-reminder data-role="user-context">\n<user_info>\n'
                              'OS Version: win32\n</user_info>\n</system-reminder>\n'
                              'Alpha 的首条用户消息'},
                     ],
         'sessionId': '11111111-1111-1111-1111-111111111111', 'cwd': r'C:\Work\Alpha'},
        # 一级（custom_title）应压过本条 aiTitle
        {'timestamp': 1785000060000, 'type': 'ai-title', 'aiTitle': 'Alpha AI 标题（应被 custom_title 覆盖）',
         'sessionId': '11111111-1111-1111-1111-111111111111', 'cwd': r'C:\Work\Alpha'},
    ],
    '77777777-7777-7777-7777-777777777777': [
        # aiTitle 后出现者覆盖先出现者，且应压过 DB 的 title
        {'timestamp': 1784100000000, 'type': 'ai-title', 'aiTitle': 'AI 标题 X（旧）',
         'sessionId': '77777777-7777-7777-7777-777777777777', 'cwd': r'C:\Work\Epsilon'},
        {'timestamp': 1784100060000, 'type': 'ai-title', 'aiTitle': 'AI 标题 X（aiTitle 胜出）',
         'sessionId': '77777777-7777-7777-7777-777777777777', 'cwd': r'C:\Work\Epsilon'},
    ],
    '55555555-5555-5555-5555-555555555555': [
        {'timestamp': 1784300000000, 'type': 'message', 'role': 'user',
         'content': [{'type': 'input_text',
                      'text': '<system-reminder data-role="user-context">\n<user_info>\n'
                              'OS Version: win32\nShell: bash\nWorkspace Folder: C:\\Work\\Gamma\n'
                              '</user_info>\n<additional_data>\n<current_time>\n'
                              'Monday, September 21, 2026 at 09:00:00 GMT+8\n</current_time>\n'
                              '</additional_data>\n</system-reminder>\n' + LEVEL4_BODY},
                     ],
         'sessionId': '55555555-5555-5555-5555-555555555555', 'cwd': r'C:\Work\Gamma'},
    ],
    'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb': [
        {'timestamp': 1784400000000, 'type': 'message', 'role': 'user',
         'content': [{'type': 'input_text', 'text': 'Theta 的第一个问题'}],
         'sessionId': 'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb', 'cwd': r'C:\Work\Theta'},
        {'timestamp': 1784400010000, 'type': 'message', 'role': 'assistant', 'status': 'completed',
         'content': [{'type': 'output_text', 'text': 'r1'}],
         'providerData': {'messageId': 'bb-turn-1a', 'model': 'hy3',
                          'rawUsage': {'input_tokens': 100, 'output_tokens': 20, 'cache_read_input_tokens': 30}},
         'sessionId': 'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb', 'cwd': r'C:\Work\Theta'},
        {'timestamp': 1784400020000, 'type': 'message', 'role': 'assistant', 'status': 'completed',
         'content': [{'type': 'output_text', 'text': 'r2'}],
         'providerData': {'messageId': 'bb-turn-1b', 'model': 'hy3',
                          'rawUsage': {'input_tokens': 50, 'output_tokens': 10, 'cache_read_input_tokens': 15}},
         'sessionId': 'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb', 'cwd': r'C:\Work\Theta'},
        {'timestamp': 1784400030000, 'type': 'message', 'role': 'user',
         'content': [{'type': 'input_text', 'text': '<user_query>Theta 的第二个问题</user_query>'}],
         'sessionId': 'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb', 'cwd': r'C:\Work\Theta'},
        {'timestamp': 1784400040000, 'type': 'message', 'role': 'assistant', 'status': 'completed',
         'content': [{'type': 'output_text', 'text': 'r3'}],
         'providerData': {'messageId': 'bb-turn-2a', 'model': 'hy3',
                          'rawUsage': {'input_tokens': 200, 'output_tokens': 40, 'cache_read_input_tokens': 60}},
         'sessionId': 'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb', 'cwd': r'C:\Work\Theta'},
    ],
}

for sid, lines in transcripts.items():
    path = os.path.join(project_dir, sid + '.jsonl')
    with open(path, 'w', encoding='utf-8') as f:
        for line in lines:
            f.write(json.dumps(line, ensure_ascii=False) + '\n')
    print('fixture transcript created:', path)

# ── 轮次统计（-Turns）用量样例 ────────────────────────────────────────────
# 在标题样例基础上追加带 usage 的 assistant 行，使 fixture 同时覆盖轮次口径：
#   1111：两条主链轮次（150 + 300 Token，credit 12.5 + 30.0 = 42.5，与 DB credit_json 一致）
#        + 一个子智能体文件（600 Token，时间戳落在两轮之间 → 归属第二轮）
#   2222：一条主链轮次（60 Token，无 credit 字段；DB 亦无积分）→ 轮次视图积分列 '-'
# 子智能体布局与真实数据一致：projects/<sid>/subagents/agent-*.jsonl（引擎 os.walk 发现）。
def _wb_assistant_line(ts, message_id, usage, sid, cwd, credit=None, request_model_id=None):
    raw = dict(usage)
    if credit is not None:
        raw['credit'] = credit
    pd = {'messageId': message_id, 'model': 'hy3', 'rawUsage': raw}
    if request_model_id is not None:
        pd['requestModelId'] = request_model_id
    return {
        'timestamp': ts, 'type': 'message', 'role': 'assistant', 'status': 'completed',
        'content': [{'type': 'output_text', 'text': 'fixture assistant reply'}],
        'providerData': pd,
        'sessionId': sid, 'cwd': cwd,
    }

def _wb_assistant_line_plain(ts, usage, sid, cwd):
    # 无 providerData 的形态：usage 挂在 message 下（credit 无处可记 → 轮次积分缺失）
    return {
        'timestamp': ts, 'type': 'message', 'role': 'assistant', 'status': 'completed',
        'message': {'usage': usage},
        'sessionId': sid, 'cwd': cwd,
    }

SID_1111 = '11111111-1111-1111-1111-111111111111'
SID_2222 = '22222222-2222-2222-2222-222222222222'

turns_1111 = [
    _wb_assistant_line(1785000010000, 'msg-turn-1',
                       {'input_tokens': 100, 'output_tokens': 20, 'cache_read_input_tokens': 30},
                       SID_1111, r'C:\Work\Alpha', credit=12.5),
    _wb_assistant_line(1785000030000, 'msg-turn-2',
                       {'input_tokens': 200, 'output_tokens': 40, 'cache_read_input_tokens': 60},
                       SID_1111, r'C:\Work\Alpha', credit=30.0),
]
with open(os.path.join(project_dir, SID_1111 + '.jsonl'), 'a', encoding='utf-8') as f:
    for line in turns_1111:
        f.write(json.dumps(line, ensure_ascii=False) + '\n')

with open(os.path.join(project_dir, SID_2222 + '.jsonl'), 'a', encoding='utf-8') as f:
    f.write(json.dumps(_wb_assistant_line_plain(
        1785100010000, {'input_tokens': 50, 'output_tokens': 10}, SID_2222, r'D:\Demo\项目协作'),
        ensure_ascii=False) + '\n')

# 1111 的子智能体：时间戳 1785000020000 落在两轮之间 → 引擎归入第二轮（ts >= 子行 ts 的最近轮次）
sub_dir = os.path.join(project_dir, SID_1111, 'subagents')
os.makedirs(sub_dir, exist_ok=True)
with open(os.path.join(sub_dir, 'agent-001.jsonl'), 'w', encoding='utf-8') as f:
    f.write(json.dumps(_wb_assistant_line_plain(
        1785000020000, {'input_tokens': 500, 'output_tokens': 100}, SID_1111, r'C:\Work\Alpha'),
        ensure_ascii=False) + '\n')
print('fixture turns/subagents created under:', project_dir)

# ── 子智能体模型 / 状态派生样例 ─────────────────────────────────────────────
# 布局与真实数据一致：projects/<父会话id>/subagents/agent-<id>.jsonl；
# 父会话 id 由路径给出，asq 据此派生状态：
#   agent-002：父 1111 transcript 有 [Agent ID: agent-002] 的 completed 结果 → completed（直接证据）；
#              其 providerData.model='hy3' → 模型命中（BUG-SUBAGENT-MODEL-EMPTY 修复点）
#   agent-003：父 8888 status=working 且无结果 → working（父状态兜底）；无 providerData → 模型留空
#   agent-004：父 99999999 无 DB 行、无 transcript → 状态 ''（不可知，列表渲染 '-'）
SID_8888 = '88888888-8888-8888-8888-888888888888'
SID_9999 = '99999999-9999-9999-9999-999999999999'

def _wb_agent_call(ts, call_id, sid, cwd):
    # function_call 行不带 usage，不参与 Token 统计（compute_tokens 只认带 usage 的行）
    return {
        'timestamp': ts, 'type': 'function_call', 'name': 'Agent',
        'id': call_id, 'callId': call_id, 'status': 'completed',
        'arguments': json.dumps({'description': 'fixture subagent dispatch',
                                 'prompt': 'do work', 'subagent_type': 'general'}, ensure_ascii=False),
        'sessionId': sid, 'cwd': cwd,
    }

def _wb_agent_result(ts, call_id, agent_sid, sid, cwd):
    # 真实数据中 agentId 记录在结果输出文本末尾：[Agent ID: agent-<id>]
    return {
        'timestamp': ts, 'type': 'function_call_result', 'name': 'Agent',
        'id': call_id + '-result', 'parentId': call_id, 'callId': call_id, 'status': 'completed',
        'output': {'type': 'text', 'text': 'fixture subagent report\n\n[Agent ID: %s]' % agent_sid},
        'sessionId': sid, 'cwd': cwd,
    }

# 1111 transcript 追加一条 Agent 调用与其 completed 结果（agent-002 的直接证据）
with open(os.path.join(project_dir, SID_1111 + '.jsonl'), 'a', encoding='utf-8') as f:
    f.write(json.dumps(_wb_agent_call(1785000035000, 'call-agent-002', SID_1111, r'C:\Work\Alpha'), ensure_ascii=False) + '\n')
    f.write(json.dumps(_wb_agent_result(1785000038000, 'call-agent-002', 'agent-002', SID_1111, r'C:\Work\Alpha'), ensure_ascii=False) + '\n')

# agent-002：带 providerData.model 的用量行（模型修复的命中用例）；
# 带 credit=7.5 → ActualCredits=7.5（子智能体实际积分有数值的断言用例；
# 其 Credits 仍为 None → 显示积分口径渲染 '-'，两口径对照）
with open(os.path.join(sub_dir, 'agent-002.jsonl'), 'w', encoding='utf-8') as f:
    f.write(json.dumps(_wb_assistant_line(
        1785000040000, 'msg-agent-002',
        {'input_tokens': 500, 'output_tokens': 100}, SID_1111, r'C:\Work\Alpha', credit=7.5),
        ensure_ascii=False) + '\n')

# 8888 transcript：一条用户消息 + 一条尚未返回结果的 Agent 调用（派发进行中）
with open(os.path.join(project_dir, SID_8888 + '.jsonl'), 'w', encoding='utf-8') as f:
    f.write(json.dumps({'timestamp': 1786000000000, 'type': 'message', 'role': 'user',
                        'content': [{'type': 'input_text', 'text': 'Zeta 的首条用户消息'}],
                        'sessionId': SID_8888, 'cwd': r'C:\Work\Zeta'}, ensure_ascii=False) + '\n')
    f.write(json.dumps(_wb_agent_call(1786000005000, 'call-agent-003', SID_8888, r'C:\Work\Zeta'), ensure_ascii=False) + '\n')

sub_dir = os.path.join(project_dir, SID_8888, 'subagents')
os.makedirs(sub_dir, exist_ok=True)
with open(os.path.join(sub_dir, 'agent-003.jsonl'), 'w', encoding='utf-8') as f:
    f.write(json.dumps(_wb_assistant_line_plain(
        1786000010000, {'input_tokens': 300, 'output_tokens': 50}, SID_8888, r'C:\Work\Zeta'),
        ensure_ascii=False) + '\n')

# 9999：无 DB 行、无父 transcript（父会话不可知 → 状态 '-'）
sub_dir = os.path.join(project_dir, SID_9999, 'subagents')
os.makedirs(sub_dir, exist_ok=True)
with open(os.path.join(sub_dir, 'agent-004.jsonl'), 'w', encoding='utf-8') as f:
    f.write(json.dumps(_wb_assistant_line_plain(
        1786100000000, {'input_tokens': 200, 'output_tokens': 40}, SID_9999, r'C:\Work\Eta'),
        ensure_ascii=False) + '\n')

# agent-005（父 1111）：providerData.model 为裸名 'k3-256k'、requestModelId 为
# 'custom-local:k3-256k'（与真实 BYOK 子智能体记录一致）→ 引擎应优先取 requestModelId，
# Model = 'custom-local:k3-256k'，视图层显示 BYOK:k3-256k（与主会话 DB 口径一致）。
sub_dir = os.path.join(project_dir, SID_1111, 'subagents')
with open(os.path.join(sub_dir, 'agent-005.jsonl'), 'w', encoding='utf-8') as f:
    line = _wb_assistant_line(
        1785000050000, 'msg-agent-005',
        {'input_tokens': 120, 'output_tokens': 30}, SID_1111, r'C:\Work\Alpha',
        request_model_id='custom-local:k3-256k')
    line['providerData']['model'] = 'k3-256k'
    f.write(json.dumps(line, ensure_ascii=False) + '\n')
print('fixture subagent model/status samples created')
