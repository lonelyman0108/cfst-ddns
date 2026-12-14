// Package store 封装 SQLite 持久化。
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"github.com/lonelyman0108/cfst-ddns/internal/i18n"
	"github.com/lonelyman0108/cfst-ddns/internal/schema"
	"github.com/lonelyman0108/cfst-ddns/internal/secret"
)

// Store 为数据访问入口。
type Store struct {
	DB  *gorm.DB
	box *secret.Box
}

// ErrNotFound 表示记录不存在。
var ErrNotFound = gorm.ErrRecordNotFound

// Open 打开数据库并执行迁移。
func Open(path string, box *secret.Box) (*Store, error) {
	dsn := path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1) // SQLite 单写者，避免 SQLITE_BUSY
	if err := db.AutoMigrate(&User{}, &KV{}, &Account{}, &Notifier{}, &Task{}, &Run{}, &RecordState{}, &HealthState{}, &HealthCheck{}, &NotifyState{}); err != nil {
		return nil, fmt.Errorf("数据库迁移失败: %w", err)
	}
	if err := migrateNotifierEvents(db); err != nil {
		return nil, fmt.Errorf("迁移通知事件配置失败: %w", err)
	}
	return &Store{DB: db, box: box}, nil
}

// migrateNotifierEvents 将历史仅配置布尔开关的通知渠道无损迁移到细粒度 events 字段。
func migrateNotifierEvents(db *gorm.DB) error {
	var rows []Notifier
	if err := db.Where("events IS NULL OR events = ''").Find(&rows).Error; err != nil {
		return err
	}
	for i := range rows {
		n := &rows[i]
		n.Events = LegacyEventsFromFlags(n.OnSuccess, n.OnFailure, n.OnlyOnChange, n.OnUpdate)
		if err := db.Model(n).Select("events").Updates(n).Error; err != nil {
			return err
		}
	}
	return nil
}

// WithDB 返回使用指定连接（如事务）的副本。
func (s *Store) WithDB(db *gorm.DB) *Store { return &Store{DB: db, box: s.box} }

// Close 关闭数据库。
func (s *Store) Close() error {
	sqlDB, err := s.DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// ---------- 配置加解密 ----------

func (s *Store) sealConfig(cfg schema.Config) (string, error) {
	b, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	return s.box.Encrypt(b)
}

func (s *Store) openConfig(enc string) (schema.Config, error) {
	cfg := schema.Config{}
	if enc == "" {
		return cfg, nil
	}
	b, err := s.box.Decrypt(enc)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// ---------- 账号 ----------

func (s *Store) ListAccounts() ([]Account, error) {
	var list []Account
	if err := s.DB.Order("id").Find(&list).Error; err != nil {
		return nil, err
	}
	for i := range list {
		cfg, err := s.openConfig(list[i].ConfigEnc)
		if err != nil {
			return nil, err
		}
		list[i].Config = cfg
	}
	return list, nil
}

func (s *Store) GetAccount(id uint) (*Account, error) {
	var a Account
	if err := s.DB.First(&a, id).Error; err != nil {
		return nil, err
	}
	cfg, err := s.openConfig(a.ConfigEnc)
	if err != nil {
		return nil, err
	}
	a.Config = cfg
	return &a, nil
}

func (s *Store) SaveAccount(a *Account) error {
	enc, err := s.sealConfig(a.Config)
	if err != nil {
		return err
	}
	a.ConfigEnc = enc
	return s.DB.Save(a).Error
}

// ---------- 通知 ----------

func (s *Store) ListNotifiers() ([]Notifier, error) {
	var list []Notifier
	if err := s.DB.Order("id").Find(&list).Error; err != nil {
		return nil, err
	}
	for i := range list {
		cfg, err := s.openConfig(list[i].ConfigEnc)
		if err != nil {
			return nil, err
		}
		list[i].Config = cfg
		list[i].Events = list[i].EffectiveEvents()
		list[i].SyncLegacyFlags()
	}
	return list, nil
}

func (s *Store) GetNotifier(id uint) (*Notifier, error) {
	var n Notifier
	if err := s.DB.First(&n, id).Error; err != nil {
		return nil, err
	}
	cfg, err := s.openConfig(n.ConfigEnc)
	if err != nil {
		return nil, err
	}
	n.Config = cfg
	n.Events = n.EffectiveEvents()
	n.SyncLegacyFlags()
	return &n, nil
}

func (s *Store) SaveNotifier(n *Notifier) error {
	n.Events = n.EffectiveEvents()
	n.SyncLegacyFlags()
	enc, err := s.sealConfig(n.Config)
	if err != nil {
		return err
	}
	n.ConfigEnc = enc
	return s.DB.Save(n).Error
}

// ---------- 通知去重状态 ----------

func (s *Store) GetNotifyState(taskID, notifierID uint, scope string) (*NotifyState, error) {
	var state NotifyState
	err := s.DB.First(&state, "task_id = ? AND notifier_id = ? AND scope = ?", taskID, notifierID, scope).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return &NotifyState{TaskID: taskID, NotifierID: notifierID, Scope: scope}, nil
		}
		return nil, err
	}
	return &state, nil
}

func (s *Store) SaveNotifyState(state NotifyState) error {
	state.UpdatedAt = time.Now()
	return s.DB.Save(&state).Error
}

func (s *Store) ResetNotifyStates(taskID uint, scopes ...string) error {
	if len(scopes) == 0 {
		return nil
	}
	return s.DB.Where("task_id = ? AND scope IN ?", taskID, scopes).Delete(&NotifyState{}).Error
}

// ---------- 任务 ----------

func (s *Store) ListTasks() ([]Task, error) {
	var list []Task
	return list, s.DB.Order("id").Find(&list).Error
}

func (s *Store) GetTask(id uint) (*Task, error) {
	var t Task
	if err := s.DB.First(&t, id).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

// ---------- 设置 ----------

// Settings 为可在界面修改的系统设置。
type Settings struct {
	GithubMirror         string `json:"githubMirror"`
	HistoryRetentionDays int    `json:"historyRetentionDays"`
	HookEnabled          bool   `json:"hookEnabled"`
	HookToken            string `json:"hookToken"`
	NotifyTitlePrefix    string `json:"notifyTitlePrefix"`
	OnboardingDismissed  bool   `json:"onboardingDismissed"` // 仪表盘入门清单是否已关闭
	UpdateCheck          bool   `json:"updateCheck"`         // 自动检查新版本
}

const (
	keyMirror    = "github_mirror"
	keyRetention = "history_retention_days"
	keyHookOn    = "hook_enabled"
	keyHookToken = "hook_token"
	keyPrefix    = "notify_title_prefix"
	keyOnboard   = "onboarding_dismissed"
	keyUpdate    = "update_check"
	keyJWTSecret = "jwt_secret"
)

func (s *Store) get(key string) (string, bool) {
	var kv KV
	if err := s.DB.First(&kv, "key = ?", key).Error; err != nil {
		return "", false
	}
	return kv.Value, true
}

func (s *Store) set(tx *gorm.DB, key, value string) error {
	return tx.Save(&KV{Key: key, Value: value}).Error
}

// DefaultSettings 返回设置的缺省值。
func DefaultSettings() Settings {
	return Settings{HistoryRetentionDays: 30, NotifyTitlePrefix: "CFST DDNS", UpdateCheck: true}
}

// GetSettings 读取设置，未保存过的项使用缺省值。
func (s *Store) GetSettings() Settings {
	st := DefaultSettings()
	if v, ok := s.get(keyMirror); ok {
		st.GithubMirror = v
	}
	if v, ok := s.get(keyRetention); ok {
		if n, err := strconv.Atoi(v); err == nil {
			st.HistoryRetentionDays = n
		}
	}
	if v, ok := s.get(keyHookOn); ok {
		st.HookEnabled = v == "true"
	}
	if v, ok := s.get(keyHookToken); ok {
		st.HookToken = v
	}
	if v, ok := s.get(keyPrefix); ok {
		st.NotifyTitlePrefix = v
	}
	if v, ok := s.get(keyOnboard); ok {
		st.OnboardingDismissed = v == "true"
	}
	if v, ok := s.get(keyUpdate); ok {
		st.UpdateCheck = v == "true"
	}
	return st
}

// SaveSettings 保存设置。
func (s *Store) SaveSettings(st Settings) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		for k, v := range map[string]string{
			keyMirror:    st.GithubMirror,
			keyRetention: strconv.Itoa(st.HistoryRetentionDays),
			keyHookOn:    strconv.FormatBool(st.HookEnabled),
			keyHookToken: st.HookToken,
			keyPrefix:    st.NotifyTitlePrefix,
			keyOnboard:   strconv.FormatBool(st.OnboardingDismissed),
			keyUpdate:    strconv.FormatBool(st.UpdateCheck),
		} {
			if err := s.set(tx, k, v); err != nil {
				return err
			}
		}
		return nil
	})
}

// Value 读取一个内部状态值，不存在时返回空串。
func (s *Store) Value(key string) string {
	v, _ := s.get(key)
	return v
}

// SetValue 保存一个内部状态值。
func (s *Store) SetValue(key, value string) error { return s.set(s.DB, key, value) }

// JWTSecret 返回签名密钥，不存在时生成。
func (s *Store) JWTSecret() ([]byte, error) {
	if v, ok := s.get(keyJWTSecret); ok && v != "" {
		return hex.DecodeString(v)
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	if err := s.set(s.DB, keyJWTSecret, hex.EncodeToString(b)); err != nil {
		return nil, err
	}
	return b, nil
}

// RandomToken 生成十六进制随机串。
func RandomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---------- 用户 ----------

func (s *Store) GetUser() (*User, error) {
	var u User
	if err := s.DB.Order("id").First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) Initialized() bool {
	_, err := s.GetUser()
	return err == nil
}

// ---------- 记录状态 ----------

// UpsertRecordState 保存目标记录最近一次写入的值。
func (s *Store) UpsertRecordState(st RecordState) error {
	st.ID = 0
	st.UpdatedAt = time.Now()
	return s.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "task_id"}, {Name: "account_id"}, {Name: "fqdn"}, {Name: "type"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&st).Error
}

// ---------- 健康检查 ----------

// GetHealthState 返回任务健康状态；首次读取不存在时返回零值状态。
func (s *Store) GetHealthState(taskID uint) (*HealthState, error) {
	var state HealthState
	if err := s.DB.First(&state, "task_id = ?", taskID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return &HealthState{TaskID: taskID}, nil
		}
		return nil, err
	}
	return &state, nil
}

// SaveHealthState 保存任务健康状态。
func (s *Store) SaveHealthState(state HealthState) error {
	state.UpdatedAt = time.Now()
	return s.DB.Save(&state).Error
}

// CreateHealthCheck 保存一次健康检查批次。
func (s *Store) CreateHealthCheck(check *HealthCheck) error {
	if check.Results == nil {
		check.Results = []HealthResult{}
	}
	return s.DB.Create(check).Error
}

// ListHealthChecks 返回任务最近的健康检查记录。
func (s *Store) ListHealthChecks(taskID uint, limit int) ([]HealthCheck, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	list := []HealthCheck{}
	err := s.DB.Where("task_id = ?", taskID).Order("checked_at DESC, id DESC").Limit(limit).Find(&list).Error
	for i := range list {
		if list[i].Results == nil {
			list[i].Results = []HealthResult{}
		}
	}
	return list, err
}

// PurgeHealthChecks 删除早于指定天数的健康检查记录。
func (s *Store) PurgeHealthChecks(days int) (int64, error) {
	if days <= 0 {
		return 0, i18n.New("天数必须大于 0")
	}
	before := time.Now().AddDate(0, 0, -days)
	var count int64
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&Run{}).Where("health_check_id IN (?)", tx.Model(&HealthCheck{}).Select("id").Where("created_at < ?", before)).Update("health_check_id", nil).Error; err != nil {
			return err
		}
		res := tx.Where("created_at < ?", before).Delete(&HealthCheck{})
		count = res.RowsAffected
		return res.Error
	})
	return count, err
}

// ---------- 执行记录 ----------

// PurgeRuns 删除早于指定天数的执行记录。
func (s *Store) PurgeRuns(days int) (int64, error) {
	if days <= 0 {
		return 0, i18n.New("天数必须大于 0")
	}
	before := time.Now().AddDate(0, 0, -days)
	var count int64
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Where("created_at < ? AND status NOT IN ?", before, []string{StatusQueued, StatusRunning}).Delete(&Run{})
		if res.Error != nil {
			return res.Error
		}
		count = res.RowsAffected
		st := s.WithDB(tx)
		if err := st.ClearStaleHealthRunLinks(); err != nil {
			return err
		}
		_, err := st.PurgeHealthChecks(days)
		return err
	})
	return count, err
}

// ClearStaleHealthRunLinks keeps health API links valid after history deletion.
func (s *Store) ClearStaleHealthRunLinks() error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		ids := tx.Model(&Run{}).Select("id")
		if err := tx.Model(&HealthState{}).Where("last_triggered_run_id IS NOT NULL AND last_triggered_run_id NOT IN (?)", ids).Update("last_triggered_run_id", nil).Error; err != nil {
			return err
		}
		return tx.Model(&HealthCheck{}).Where("triggered_run_id IS NOT NULL AND triggered_run_id NOT IN (?)", ids).Update("triggered_run_id", nil).Error
	})
}
