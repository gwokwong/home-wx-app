package config

import (
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestTrafficAdsAreOptionalAndValidated(t *testing.T) {
	t.Setenv("FH_ENV", "test")
	t.Setenv("WX_AD_TIMELINE_UNIT_ID", "")
	t.Setenv("WX_AD_PROFILE_UNIT_ID", "")
	c, e := Load()
	if e != nil {
		t.Fatal(e)
	}
	if len(c.AdUnits) != 0 {
		t.Fatal("empty ad configuration should disable ads")
	}
	t.Setenv("WX_AD_PROFILE_UNIT_ID", "adunit-0123456789abcdef")
	c, e = Load()
	if e != nil || c.AdUnits["profile"] != "adunit-0123456789abcdef" {
		t.Fatal(c, e)
	}
	t.Setenv("WX_AD_TIMELINE_UNIT_ID", "placeholder")
	if _, e = Load(); e == nil {
		t.Fatal("invalid ad unit was accepted")
	}
}

func TestExternalMySQLTLSAndDSNOverride(t *testing.T) {
	t.Setenv("FH_ENV", "test")
	t.Setenv("FH_MYSQL_DSN", "")
	t.Setenv("FH_MYSQL_HOST", "database.internal.test")
	t.Setenv("FH_MYSQL_PORT", "3306")
	t.Setenv("FH_MYSQL_USER", "family")
	t.Setenv("FH_MYSQL_PASSWORD", "dollar$hash#with:colon@at")
	t.Setenv("FH_MYSQL_NAME", "family_handover")
	t.Setenv("FH_MYSQL_TLS", "true")
	t.Setenv("FH_MYSQL_CA_FILE", "")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	db, err := mysql.ParseDSN(c.MySQL.DSN)
	if err != nil {
		t.Fatal(err)
	}
	if db.Addr != "database.internal.test:3306" || db.Passwd != "dollar$hash#with:colon@at" || db.TLSConfig != "true" || !db.ParseTime || db.Loc.String() != "Asia/Shanghai" {
		t.Fatal("external database settings changed")
	}
	t.Setenv("FH_MYSQL_DSN", "override:password@tcp(other.internal.test:3307)/custom?parseTime=true")
	t.Setenv("FH_MYSQL_CA_FILE", "/missing-ca.pem")
	c, err = Load()
	if err != nil || !strings.Contains(c.MySQL.DSN, "other.internal.test:3307") {
		t.Fatal("explicit DSN must override split config", err)
	}
	t.Setenv("FH_MYSQL_DSN", "")
	if _, err = Load(); err == nil {
		t.Fatal("missing explicit CA file accepted")
	}
}

func TestProductionRejectsPlaceholderConfigAndDemo(t *testing.T) {
	t.Setenv("FH_ENV", "prod")
	t.Setenv("FH_DEMO_MODE", "false")
	t.Setenv("FH_PUBLIC_BASE", "https://care.internal.test")
	t.Setenv("FH_JWT_SECRET", strings.Repeat("a", 64))
	t.Setenv("WX_APPID", "wx0123456789abcdef")
	t.Setenv("WX_SECRET", "test-only-secret")
	t.Setenv("WX_SEC_CHECK", "true")
	t.Setenv("FH_MYSQL_DSN", "family:password@tcp(db.internal.test:3306)/family_handover")
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FH_MYSQL_DSN", "family:CHANGE_ME@tcp(db.internal.test:3306)/family_handover")
	if _, err := Load(); err == nil {
		t.Fatal("placeholder password accepted")
	}
	t.Setenv("FH_MYSQL_DSN", "family:password@tcp(db.internal.test:3306)/family_handover")
	t.Setenv("FH_DEMO_MODE", "true")
	if _, err := Load(); err == nil {
		t.Fatal("production demo configuration accepted")
	}
}
