package api_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"testing"
)

type catalogConfig struct {
	Defaults, Overrides map[string]string
	Endpoints           []string
}

func (p platform) config(t *testing.T, token, warehouse string) catalogConfig {
	t.Helper()
	got := p.asCatalogClient(t, token, "config?warehouse="+warehouse)
	var config catalogConfig
	if err := json.Unmarshal([]byte(got.body), &config); err != nil || got.status != http.StatusOK {
		t.Fatalf("config of %s = %d %s", warehouse, got.status, got.body)
	}
	return config
}

func mustBeIcebergError(t *testing.T, got answer, status int, kind string) {
	t.Helper()
	var refusal struct {
		Error struct {
			Message, Type string
			Code          int
		}
	}
	if err := json.Unmarshal([]byte(got.body), &refusal); err != nil || got.status != status ||
		refusal.Error.Type != kind || refusal.Error.Code != status || refusal.Error.Message == "" {
		t.Errorf("answer = %d %s, want %d %s", got.status, got.body, status, kind)
	}
}

func TestClientGetsTheConfigurationOfItsCatalog(t *testing.T) {
	platform, storage, owner := startWithStorage(t, "sales")
	owner.createCatalog("sales", "lake")
	owner.createCatalog("sales", "archive")
	spark := owner.createAccount("sales", "spark")
	owner.giveAccount("sales", spark.Account.ID, "read", "lake")
	owner.giveAccount("sales", spark.Account.ID, "read", "archive")
	token := platform.token(t, spark)

	lake := platform.config(t, token, "sales/lake")
	want := catalogConfig{
		Defaults:  map[string]string{"rest-catalog-purge": "true"},
		Overrides: map[string]string{"prefix": lake.Overrides["prefix"], "token-exchange-enabled": "false"},
		Endpoints: []string{
			"GET /v1/config",
			"GET /v1/{prefix}/namespaces",
			"POST /v1/{prefix}/namespaces",
			"GET /v1/{prefix}/namespaces/{namespace}",
			"HEAD /v1/{prefix}/namespaces/{namespace}",
			"DELETE /v1/{prefix}/namespaces/{namespace}",
			"POST /v1/{prefix}/namespaces/{namespace}/properties",
			"GET /v1/{prefix}/namespaces/{namespace}/tables",
			"POST /v1/{prefix}/namespaces/{namespace}/tables",
			"POST /v1/{prefix}/namespaces/{namespace}/register",
			"GET /v1/{prefix}/namespaces/{namespace}/tables/{table}",
			"HEAD /v1/{prefix}/namespaces/{namespace}/tables/{table}",
			"POST /v1/{prefix}/namespaces/{namespace}/tables/{table}",
			"DELETE /v1/{prefix}/namespaces/{namespace}/tables/{table}",
			"GET /v1/{prefix}/namespaces/{namespace}/tables/{table}/credentials",
			"POST /v1/{prefix}/tables/rename",
			"POST /v1/{prefix}/transactions/commit",
		},
	}
	if !reflect.DeepEqual(lake, want) {
		t.Errorf("config = %+v, want %+v", lake, want)
	}
	// A bucket is named after its catalog's id.
	archive := platform.config(t, token, "sales/archive")
	for _, config := range []catalogConfig{lake, archive} {
		if !slices.Contains(storage.buckets(t), "cs-"+config.Overrides["prefix"]) {
			t.Errorf("the prefix %q is no catalog's id", config.Overrides["prefix"])
		}
	}
	if lake.Overrides["prefix"] == archive.Overrides["prefix"] {
		t.Error("two catalogs have one prefix")
	}
}

func TestWarehouseThatTheClientMayNotReadLooksLikeNone(t *testing.T) {
	platform, _, owner := startWithStorage(t, "sales", "marketing")
	owner.createCatalog("sales", "lake")
	owner.createCatalog("sales", "archive")
	owner.createCatalog("marketing", "lake")
	owner.createCatalog("marketing", "events")
	spark, loader := owner.createAccount("sales", "spark"), owner.createAccount("sales", "loader")
	budi := platform.signIn(t, budi).mustBeSignedIn().ID
	owner.addMember("sales", "budi@example.test", "member")
	owner.give("sales", budi, "write", "lake")
	owner.giveAccount("sales", loader.Account.ID, "write", "lake")
	token := platform.token(t, spark)

	hidden := func(warehouses ...string) {
		t.Helper()
		missing := platform.asCatalogClient(t, token, "config?warehouse=sales/nothing")
		mustBeIcebergError(t, missing, 404, "NoSuchWarehouseException")
		for _, warehouse := range warehouses {
			if got := platform.asCatalogClient(t, token, "config?warehouse="+warehouse); got.status != 404 || got.body != missing.body {
				t.Errorf("%q = %d %s, want %s", warehouse, got.status, got.body, missing.body)
			}
		}
	}
	hidden("sales/lake", "sales/archive")

	for _, level := range []string{"read", "write"} {
		for _, object := range []string{"lake", "lake.raw", "lake.raw.orders"} {
			owner.giveAccount("sales", spark.Account.ID, level, object)
			platform.config(t, token, "sales/lake")
			hidden("sales/archive", "marketing/lake", "marketing/events", "nothing/lake", "sales", "sales/", "/lake", "lake",
				"sales/lake/", "sales/lake/raw", "Sales/lake", "sales/Lake", "sales.lake", "/")
			for _, one := range owner.grants("sales") {
				if one.Principal.ID == spark.Account.ID {
					owner.mustTake("sales", one.ID)
				}
			}
			hidden("sales/lake")
		}
	}
	owner.giveAccount("sales", spark.Account.ID, "read", "future")
	hidden("sales/future")
}

func TestConfigurationNeedsAWarehouse(t *testing.T) {
	platform, _, spark := startWithAccount(t)
	token := platform.token(t, spark)
	for _, path := range []string{"config", "config?warehouse=", "config?catalog=sales/lake"} {
		mustBeIcebergError(t, platform.asCatalogClient(t, token, path), 400, "BadRequestException")
	}
}

func TestCatalogNeedsATokenOfAServiceAccount(t *testing.T) {
	platform, owner, spark := startWithAccount(t)
	missing := platform.asCatalogClient(t, "", "config?warehouse=sales/lake")
	wrong := platform.asCatalogClient(t, "token", "config?warehouse=sales/lake")
	basic := platform.browser(t).send("GET", "/iceberg/v1/config?warehouse=sales/lake", http.Header{"Authorization": {"Basic " + platform.token(t, spark)}})
	session := owner.open("/iceberg/v1/config?warehouse=sales/lake")
	for name, got := range map[string]answer{
		"no token": missing, "a wrong token": wrong, "another scheme": basic.answer, "an owner's session": session.answer,
	} {
		t.Run(name, func(t *testing.T) {
			mustBeIcebergError(t, got, 401, "NotAuthorizedException")
			if got.header.Get("WWW-Authenticate") != "Bearer" {
				t.Errorf("WWW-Authenticate = %q", got.header.Get("WWW-Authenticate"))
			}
		})
	}
}

func TestCatalogRefusesWhatItDoesNotServe(t *testing.T) {
	platform, _, spark := startWithAccount(t)
	token := platform.token(t, spark)
	for _, path := range []string{"nothing", "1/views", "oauth/tokens", "config/"} {
		mustBeIcebergError(t, platform.asCatalogClient(t, token, path), 406, "UnsupportedOperationException")
	}
	mustBeIcebergError(t, request(t, http.MethodPost, platform.url+"/iceberg/v1/config"), 406, "UnsupportedOperationException")
}
