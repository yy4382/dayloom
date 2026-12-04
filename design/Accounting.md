# Accounting（复式记账）模块设计

Accounting 是 DayLoom 的个人复式记账内核。底层严格遵循复式借贷平衡、定点数多币种核算、预算统计与幂等批量入账机制；各类日常快记表单、支付平台账单解析、截图 OCR 与快捷指令记账全部作为上层适配器接入标准账本接口。

---

## 一、需求文档

### 1.1 底层核心原语

1. **五类标准科目树**：所有账户和收支分类统一归入 `asset`（资产）、`liability`（负债）、`equity`（权益）、`income`（收入）、`expense`（费用）五类顶级科目，支持任意层级子科目（如 `Expenses:Food:Coffee`、`Assets:Bank:Main`）。
2. **严格复式平衡**：每笔交易（`Transaction`）由两条或以上分录（`Posting`）组成。同一结算币种下所有分录金额之和必须严格等于 0；跨币种交易通过显式换算成本（`cost_amount_minor` / `cost_currency`）配平。
3. **定点数与多币种**：所有金额以最小货币单位的整数（`BIGINT`）存储，严禁使用浮点数。系统维护按日期存储的汇率表（`exchange_rates`），支持按历史汇率或最新汇率折算为全局本位币进行汇总。
4. **不可篡改与红字冲销**：已入账交易不做硬删除。作废或撤销操作将原交易标记为 `voided` 并生成等额反向冲销分录，保留完整账本审计轨迹。
5. **预算与多维聚合**：支持针对任意科目节点（可选包含子科目）设定周期预算；支持按时间区间、科目层级、标签、`status`（`pending`/`cleared`）与 `ref_ids` 统计收支、净资产与余额。
6. **幂等批量入账与冲突检测**：底层提供通用的批量导入预览与提交接口，支持基于 `external_id` 的精确去重与基于日期、金额、账户的疑似重复检测，不把具体银行或第三方支付平台写死在核心表结构中。

### 1.2 典型上层应用场景与外围适配器

以下能力均建立在标准复式账本接口之上，不侵入核心数据模型：

- **日常极简快记**：客户端或薄辅助接口（`create_simple_expense`）接收单笔支出、收入或转账参数，在应用层直接编译为标准双边复式分录入库。
- **第三方账单导入**：微信、支付宝、各银行 CSV 解析器作为外围可插拔 `Parser` 适配器，将各自格式转换为统一中间结构后调用通用批量导入接口。
- **快捷指令、截图 OCR 与 Agent 记账**：外部自动化工具或 Agent 提取金额与商户后，通过 REST API 或 MCP 携带 `source_kind`、`external_id` 与 `reason` 直接入账。
- **项目成本与报销跟踪**：通过把交易的 `ref_ids` 指向某个任务/项目，即可在不污染会计科目树的前提下统计项目总花费；垫付待报销款项以 `pending` 状态挂入应收科目并关联跟进任务。

---

## 二、UI/UX 设计

---

## 三、代码架构设计

### 3.1 数据库表结构

```sql
CREATE TABLE currencies (
    code TEXT PRIMARY KEY,                  -- ISO 4217 币种代码，如 'CNY', 'USD', 'JPY'
    symbol TEXT NOT NULL,
    exponent SMALLINT NOT NULL DEFAULT 2
);

CREATE TABLE accounts (
    id UUID PRIMARY KEY,
    parent_id UUID REFERENCES accounts(id),
    name TEXT NOT NULL,
    full_path TEXT NOT NULL UNIQUE,
    account_type TEXT NOT NULL CHECK (account_type IN ('asset', 'liability', 'equity', 'income', 'expense')),
    default_currency TEXT NOT NULL REFERENCES currencies(code),
    icon TEXT,
    is_archived BOOLEAN NOT NULL DEFAULT FALSE,
    metadata JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE transactions (
    id UUID PRIMARY KEY,
    logical_date DATE NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    description TEXT NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'cleared' CHECK (status IN ('pending', 'cleared', 'voided')),
    voided_by_transaction_id UUID REFERENCES transactions(id),
    tags TEXT[] NOT NULL DEFAULT '{}',
    ref_ids UUID[] NOT NULL DEFAULT '{}',
    import_batch_id UUID,
    external_id TEXT,
    created_by_actor_id UUID NOT NULL REFERENCES actors(id),
    updated_by_actor_id UUID NOT NULL REFERENCES actors(id),
    source_kind TEXT NOT NULL,
    source_ref JSONB,
    metadata JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE postings (
    id UUID PRIMARY KEY,
    transaction_id UUID NOT NULL REFERENCES transactions(id) ON DELETE CASCADE,
    account_id UUID NOT NULL REFERENCES accounts(id),
    amount_minor BIGINT NOT NULL,
    currency TEXT NOT NULL REFERENCES currencies(code),
    cost_amount_minor BIGINT,
    cost_currency TEXT REFERENCES currencies(code),
    memo TEXT NOT NULL DEFAULT '',
    sort_order INT NOT NULL DEFAULT 0
);

CREATE TABLE exchange_rates (
    rate_date DATE NOT NULL,
    base_currency TEXT NOT NULL REFERENCES currencies(code),
    quote_currency TEXT NOT NULL REFERENCES currencies(code),
    rate NUMERIC(18, 8) NOT NULL,
    source TEXT NOT NULL,
    PRIMARY KEY (rate_date, base_currency, quote_currency)
);

CREATE TABLE budgets (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES accounts(id),
    period_type TEXT NOT NULL CHECK (period_type IN ('monthly', 'yearly')),
    amount_minor BIGINT NOT NULL,
    currency TEXT NOT NULL REFERENCES currencies(code),
    include_subaccounts BOOLEAN NOT NULL DEFAULT TRUE,
    effective_from DATE NOT NULL,
    effective_to DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE import_batches (
    id UUID PRIMARY KEY,
    adapter_name TEXT NOT NULL,             -- 外部解析适配器标识，非硬编码枚举
    filename TEXT NOT NULL,
    total_rows INT NOT NULL,
    imported_rows INT NOT NULL,
    skipped_rows INT NOT NULL,
    created_by_actor_id UUID NOT NULL REFERENCES actors(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_transactions_external_id
    ON transactions (created_by_actor_id, external_id)
    WHERE external_id IS NOT NULL AND status != 'voided';

CREATE INDEX idx_transactions_logical_date ON transactions (logical_date DESC, occurred_at DESC);
CREATE INDEX idx_transactions_ref_ids ON transactions USING GIN (ref_ids);
CREATE INDEX idx_postings_account ON postings (account_id);
CREATE INDEX idx_postings_tx ON postings (transaction_id);
```

### 3.2 复式平衡校验规则

在 `AccountingService.CreateTransaction` 领域层强制校验（不通过直接拒绝并回滚事务）：

1. 分录条数必须大于等于 2，且不存在 `amount_minor == 0` 的分录。
2. 按结算币种（若分录指定了 `cost_currency` 与 `cost_amount_minor` 则取成本币种，否则取分录自身 `currency` 与 `amount_minor`）分组求和。
3. 每个结算币种分组的总和必须严格等于 `0`。

### 3.3 通用批量导入与冲突检测接口

核心包仅定义标准输入结构与去重规则，具体支付渠道或银行账单的文本解析由外围适配器实现：

1. **精确去重**：检查 `(created_by_actor_id, external_id)` 是否已入账。
2. **模糊冲突提示**：若无外部流水号，比对同一 `logical_date`、相同金额与相同账户的已有有效交易，在预览响应中标记为疑似重复供调用方确认。

### 3.4 核心 API 与 MCP 接口

- `GET /api/v1/accounting/accounts` / `POST /api/v1/accounting/accounts`：科目树查询与管理。
- `POST /api/v1/accounting/transactions`：创建标准复式交易。
- `POST /api/v1/accounting/transactions/simple`：薄封装快记接口，内部直接编译为双边复式交易。
- `POST /api/v1/accounting/transactions/{id}/void`：作废并生成反向红字冲销分录。
- `GET /api/v1/accounting/reports/summary`：按日期区间返回收支、分类占比、预算进度与本位币净资产。
- `POST /api/v1/accounting/imports/preview` 与 `POST /api/v1/accounting/imports/commit`：通用批量导入预览与提交。
- MCP 工具：`create_transaction`、`create_simple_expense`、`void_transaction`、`get_account_balances`、`query_transactions`。
