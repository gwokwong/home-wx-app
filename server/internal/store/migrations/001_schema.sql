-- =============================================================
-- 家庭共育交接系统 · 建表语句（MySQL 8.0 / InnoDB / utf8mb4）
-- 以 TDD v1.3 第 2.1 节为基线；标注「扩展」的表/字段为落地所需补充。
-- 全部语句幂等（IF NOT EXISTS），服务启动时可自动执行（FH_AUTO_MIGRATE=true）。
-- 时间一律存毫秒时间戳（BIGINT），日期 DATE，时间 TIME。
-- =============================================================

-- 扩展：登录用户。session_key 仅保存在服务端，绝不下发。
CREATE TABLE IF NOT EXISTS users (
  openid        VARCHAR(64) PRIMARY KEY,
  session_key   VARCHAR(128) DEFAULT NULL,
  nickname      VARCHAR(32)   DEFAULT NULL,
  created_at    BIGINT NOT NULL,
  last_login_at BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS families (
  id            VARCHAR(36) PRIMARY KEY,
  owner_openid  VARCHAR(64) NOT NULL,
  name          VARCHAR(64) NOT NULL DEFAULT '我家',
  status        ENUM('active','dissolved') NOT NULL DEFAULT 'active',
  member_limit  SMALLINT UNSIGNED NOT NULL DEFAULT 3,   -- 扩展：成员上限（免费 3，付费 10）
  dissolve_at   BIGINT DEFAULT NULL,                    -- 扩展：进入回收站的时间，30 天后清理
  created_at    BIGINT NOT NULL,
  INDEX idx_owner (owner_openid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS babies (
  id            VARCHAR(36) PRIMARY KEY,
  family_id     VARCHAR(36) NOT NULL,
  name          VARCHAR(32) NOT NULL,
  birthday      DATE NOT NULL,
  avatar_url    VARCHAR(512) DEFAULT NULL,              -- 存家庭内文件路径，接口返回时再签名
  is_deleted    TINYINT(1) NOT NULL DEFAULT 0,          -- 扩展：软删（30 天回收站）
  deleted_at    BIGINT DEFAULT NULL,                    -- 扩展
  created_at    BIGINT NOT NULL,
  INDEX idx_family (family_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS members (
  id            VARCHAR(36) PRIMARY KEY,
  family_id     VARCHAR(36) NOT NULL,
  openid        VARCHAR(64) NOT NULL,
  nickname      VARCHAR(32) DEFAULT NULL,               -- 扩展：家庭内称呼
  role          ENUM('admin','recorder','viewer') NOT NULL,
  invited_by    VARCHAR(64) DEFAULT NULL,
  status        ENUM('pending','active','removed') NOT NULL DEFAULT 'pending',
  joined_at     BIGINT NOT NULL,
  UNIQUE KEY uk_family_openid (family_id, openid),
  INDEX idx_openid (openid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS records (
  id            VARCHAR(36) PRIMARY KEY,
  family_id     VARCHAR(36) NOT NULL,
  baby_id       VARCHAR(36) NOT NULL,
  type          ENUM('feeding','sleep','diaper','temp','food','other') NOT NULL,
  params        JSON NOT NULL,
  occurred_at   BIGINT NOT NULL,
  created_by    VARCHAR(64) NOT NULL,
  created_at    BIGINT NOT NULL,
  updated_at    BIGINT NOT NULL,
  updated_by    VARCHAR(64) DEFAULT NULL,
  is_deleted    TINYINT(1) NOT NULL DEFAULT 0,
  INDEX idx_baby_occurred (baby_id, occurred_at),
  INDEX idx_family_updated (family_id, updated_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 扩展：记录修改留痕（最近若干次改了哪个字段）
CREATE TABLE IF NOT EXISTS record_revisions (
  id            BIGINT AUTO_INCREMENT PRIMARY KEY,
  record_id     VARCHAR(36) NOT NULL,
  family_id     VARCHAR(36) NOT NULL,
  changed_by    VARCHAR(64) NOT NULL,
  diff          JSON NOT NULL,
  at            BIGINT NOT NULL,
  INDEX idx_record (record_id, at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS handovers (
  id            VARCHAR(36) PRIMARY KEY,
  family_id     VARCHAR(36) NOT NULL,
  baby_id       VARCHAR(36) NOT NULL,
  shift         ENUM('morning','noon','evening','night','custom') NOT NULL,
  window_start  BIGINT NOT NULL,
  window_end    BIGINT NOT NULL,
  summary       JSON NOT NULL,
  risks         JSON NOT NULL,
  created_by    VARCHAR(64) NOT NULL,
  created_at    BIGINT NOT NULL,
  INDEX idx_baby_window (baby_id, window_start)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS todos (
  id              VARCHAR(36) PRIMARY KEY,
  handover_id     VARCHAR(36) DEFAULT NULL,             -- 扩展：手动添加的待办不挂交班卡
  family_id       VARCHAR(36) NOT NULL,
  baby_id         VARCHAR(36) NOT NULL,                 -- 扩展
  assignee_openid VARCHAR(64) NOT NULL,
  content         VARCHAR(512) NOT NULL,
  due_at          BIGINT NOT NULL,
  status          ENUM('pending','doing','done','overdue') NOT NULL DEFAULT 'pending',
  created_by      VARCHAR(64) NOT NULL,
  done_by         VARCHAR(64) DEFAULT NULL,             -- 扩展
  done_at         BIGINT DEFAULT NULL,
  escalated_at    BIGINT DEFAULT NULL,                  -- 扩展：逾期通知管理员的时间
  created_at      BIGINT NOT NULL,                      -- 扩展
  updated_at      BIGINT NOT NULL,                      -- 扩展
  INDEX idx_handover_assignee (handover_id, assignee_openid),
  INDEX idx_family_baby_status (family_id, baby_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 照护计划模板（用户自定义的周期提醒，内容全部由用户填写，系统不提供默认值）
CREATE TABLE IF NOT EXISTS care_plans (
  id              VARCHAR(36) PRIMARY KEY,
  family_id       VARCHAR(36) NOT NULL,
  baby_id         VARCHAR(36) NOT NULL,
  title           VARCHAR(64) NOT NULL,
  note            VARCHAR(256) DEFAULT NULL,
  time_of_day     TIME NOT NULL,
  repeat_rule     JSON NOT NULL,
  start_date      DATE NOT NULL,
  end_date        DATE DEFAULT NULL,
  assignee_openid VARCHAR(64) DEFAULT NULL,
  enabled         TINYINT(1) NOT NULL DEFAULT 1,
  created_by      VARCHAR(64) NOT NULL,
  created_at      BIGINT NOT NULL,
  updated_at      BIGINT NOT NULL,
  is_deleted      TINYINT(1) NOT NULL DEFAULT 0,
  INDEX idx_baby_enabled (baby_id, enabled),
  INDEX idx_family (family_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 照护计划当日实例（每日 cron 生成，完成/跳过留痕）
CREATE TABLE IF NOT EXISTS care_plan_logs (
  id            VARCHAR(36) PRIMARY KEY,
  plan_id       VARCHAR(36) NOT NULL,
  family_id     VARCHAR(36) NOT NULL,
  baby_id       VARCHAR(36) NOT NULL,
  due_date      DATE NOT NULL,
  due_at        BIGINT NOT NULL,
  status        ENUM('pending','done','skipped','overdue') NOT NULL DEFAULT 'pending',
  done_by       VARCHAR(64) DEFAULT NULL,
  done_at       BIGINT DEFAULT NULL,
  note          VARCHAR(256) DEFAULT NULL,
  created_at    BIGINT NOT NULL,
  reminded_at   BIGINT DEFAULT NULL,                    -- 扩展：到点提醒已发送/已尝试的时间
  UNIQUE KEY uk_plan_date (plan_id, due_date),
  INDEX idx_baby_due (baby_id, due_at),
  INDEX idx_baby_date (baby_id, due_date),
  INDEX idx_family_status (family_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 兴趣班课程表模板（用户自录，无机构库/推荐/交易）
CREATE TABLE IF NOT EXISTS interest_classes (
  id              VARCHAR(36) PRIMARY KEY,
  family_id       VARCHAR(36) NOT NULL,
  baby_id         VARCHAR(36) NOT NULL,
  name            VARCHAR(64) NOT NULL,
  location        VARCHAR(128) DEFAULT NULL,
  teacher         VARCHAR(64) DEFAULT NULL,
  contact         VARCHAR(64) DEFAULT NULL,
  fee             INT DEFAULT NULL,
  fee_cycle       ENUM('month','term','once') DEFAULT NULL,
  next_pay_date   DATE DEFAULT NULL,
  weekday         TINYINT NOT NULL,
  start_time      TIME NOT NULL,
  end_time        TIME NOT NULL,
  start_date      DATE NOT NULL,
  end_date        DATE DEFAULT NULL,
  enabled         TINYINT(1) NOT NULL DEFAULT 1,
  created_by      VARCHAR(64) NOT NULL,
  created_at      BIGINT NOT NULL,
  updated_at      BIGINT NOT NULL,
  is_deleted      TINYINT(1) NOT NULL DEFAULT 0,
  reminded_pay_date DATE DEFAULT NULL,                  -- 扩展：已提醒过的缴费日
  INDEX idx_baby_enabled (baby_id, enabled),
  INDEX idx_family (family_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 课时实例（每周生成，含接送认领与到课记录）
CREATE TABLE IF NOT EXISTS class_sessions (
  id              VARCHAR(36) PRIMARY KEY,
  class_id        VARCHAR(36) NOT NULL,
  family_id       VARCHAR(36) NOT NULL,
  baby_id         VARCHAR(36) NOT NULL,
  due_date        DATE NOT NULL,
  due_at          BIGINT NOT NULL,
  status          ENUM('pending','attended','leave','absent') NOT NULL DEFAULT 'pending',
  sender_openid   VARCHAR(64) DEFAULT NULL,
  picker_openid   VARCHAR(64) DEFAULT NULL,
  note            VARCHAR(512) DEFAULT NULL,
  work_image_urls JSON DEFAULT NULL,
  done_by         VARCHAR(64) DEFAULT NULL,
  done_at         BIGINT DEFAULT NULL,
  created_at      BIGINT NOT NULL,
  reminded_at     BIGINT DEFAULT NULL,                  -- 扩展：上课提醒已发送/已尝试的时间
  UNIQUE KEY uk_class_date (class_id, due_date),
  INDEX idx_baby_due (baby_id, due_at),
  INDEX idx_baby_date (baby_id, due_date),
  INDEX idx_class_due (class_id, due_at),
  INDEX idx_family_status (family_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 扩展：宝宝码（6 位，24 小时有效）
CREATE TABLE IF NOT EXISTS invites (
  id            VARCHAR(36) PRIMARY KEY,
  family_id     VARCHAR(36) NOT NULL,
  code          VARCHAR(8) NOT NULL,
  role          ENUM('recorder','viewer') NOT NULL DEFAULT 'viewer',
  status        ENUM('active','revoked','expired') NOT NULL DEFAULT 'active',
  created_by    VARCHAR(64) NOT NULL,
  expire_at     BIGINT NOT NULL,
  created_at    BIGINT NOT NULL,
  UNIQUE KEY uk_code (code),
  INDEX idx_family (family_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS quotas (
  id            VARCHAR(36) PRIMARY KEY,
  openid        VARCHAR(64) NOT NULL,
  tmpl_id       VARCHAR(128) NOT NULL,
  remain        INT NOT NULL DEFAULT 0,
  updated_at    BIGINT NOT NULL,
  UNIQUE KEY uk_openid_tmpl (openid, tmpl_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 操作日志：既是留痕，也是写请求的幂等表（request_id 唯一）
CREATE TABLE IF NOT EXISTS op_logs (
  id            BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id     VARCHAR(36) NOT NULL DEFAULT '',
  actor         VARCHAR(64) NOT NULL,
  action        VARCHAR(64) NOT NULL,
  target        VARCHAR(64) NOT NULL DEFAULT '',
  detail        JSON DEFAULT NULL,
  request_id    VARCHAR(64) NOT NULL,
  at            BIGINT NOT NULL,
  UNIQUE KEY uk_request (request_id),
  INDEX idx_family_at (family_id, at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS pay_orders (
  id            VARCHAR(36) PRIMARY KEY,                -- 即 outTradeNo
  wx_order_id   VARCHAR(128) DEFAULT NULL,              -- 微信侧订单号 MchOrderNo
  openid        VARCHAR(64) NOT NULL,
  family_id     VARCHAR(36) NOT NULL DEFAULT '',        -- 扩展：发货目标家庭
  product_id    VARCHAR(64) NOT NULL,
  quantity      INT NOT NULL DEFAULT 1,
  status        ENUM('pending','delivered') NOT NULL DEFAULT 'pending',
  created_at    BIGINT NOT NULL,
  delivered_at  BIGINT DEFAULT NULL,                    -- 扩展
  UNIQUE KEY uk_wx_order (wx_order_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 扩展：家庭已购权益（次数型）
CREATE TABLE IF NOT EXISTS entitlements (
  family_id     VARCHAR(36) NOT NULL,
  entitlement   VARCHAR(32) NOT NULL,
  remain        INT NOT NULL DEFAULT 0,
  updated_at    BIGINT NOT NULL,
  PRIMARY KEY (family_id, entitlement)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 扩展：埋点事件
CREATE TABLE IF NOT EXISTS event_logs (
  id            BIGINT AUTO_INCREMENT PRIMARY KEY,
  family_id     VARCHAR(36) NOT NULL DEFAULT '',
  openid        VARCHAR(64) NOT NULL DEFAULT '',
  event         VARCHAR(32) NOT NULL,
  params        JSON DEFAULT NULL,
  at            BIGINT NOT NULL,
  INDEX idx_family_at (family_id, at),
  INDEX idx_event_at (event, at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 扩展：彻底删除回执
CREATE TABLE IF NOT EXISTS deletion_receipts (
  id            BIGINT AUTO_INCREMENT PRIMARY KEY,
  openid        VARCHAR(64) NOT NULL,
  family_id     VARCHAR(36) NOT NULL,
  family_name   VARCHAR(64) NOT NULL DEFAULT '',
  deleted_at    BIGINT NOT NULL,
  INDEX idx_openid (openid)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS app_config (
  cfg_key       VARCHAR(64) PRIMARY KEY,
  cfg_value     TEXT NOT NULL,
  updated_at    BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
