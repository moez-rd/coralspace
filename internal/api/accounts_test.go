package api_test

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type account struct {
	ID        string
	Name      string
	Enabled   bool
	CreatedAt time.Time
	Secrets   []accountSecret
}

type accountSecret struct {
	ID         string
	Ending     string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

type newSecret struct {
	Account account
	Secret  string
}

const accountsOfSales = "/api/projects/sales/service-accounts"

func (b *browser) accounts(project string) []account {
	b.t.Helper()
	var accounts []account
	if got := b.call("GET", "/api/projects/"+project+"/service-accounts", nil, &accounts); got.status != http.StatusOK {
		b.t.Fatalf("list the service accounts of %s = %d %s", project, got.status, got.body)
	}
	return accounts
}

func (b *browser) account(project, id string) account {
	b.t.Helper()
	for _, one := range b.accounts(project) {
		if one.ID == id {
			return one
		}
	}
	b.t.Fatalf("service account %s is not listed", id)
	return account{}
}

func (b *browser) tryAccount(project, name string) page {
	b.t.Helper()
	return b.call("POST", "/api/projects/"+project+"/service-accounts", input{"name": name}, nil)
}

func (b *browser) createAccount(project, name string) newSecret {
	b.t.Helper()
	var created newSecret
	got := b.call("POST", "/api/projects/"+project+"/service-accounts", input{"name": name}, &created)
	if got.status != http.StatusCreated {
		b.t.Fatalf("create service account %s = %d %s", name, got.status, got.body)
	}
	return created
}

func (b *browser) enableAccount(project, id string, enabled bool) account {
	b.t.Helper()
	var changed account
	got := b.call("PATCH", "/api/projects/"+project+"/service-accounts/"+id, input{"enabled": enabled}, &changed)
	if got.status != http.StatusOK {
		b.t.Fatalf("enabled = %t for service account %s = %d %s", enabled, id, got.status, got.body)
	}
	return changed
}

func (b *browser) deleteAccount(project, id string) {
	b.t.Helper()
	if got := b.call("DELETE", "/api/projects/"+project+"/service-accounts/"+id, nil, nil); got.status != http.StatusNoContent {
		b.t.Fatalf("delete service account %s = %d %s", id, got.status, got.body)
	}
}

func (b *browser) trySecret(project, account string) page {
	b.t.Helper()
	return b.call("POST", "/api/projects/"+project+"/service-accounts/"+account+"/secrets", nil, nil)
}

func (b *browser) createSecret(project, account string) newSecret {
	b.t.Helper()
	var created newSecret
	got := b.call("POST", "/api/projects/"+project+"/service-accounts/"+account+"/secrets", nil, &created)
	if got.status != http.StatusCreated {
		b.t.Fatalf("create a secret = %d %s", got.status, got.body)
	}
	return created
}

func (b *browser) revoke(project, account, secret string) {
	b.t.Helper()
	got := b.call("DELETE", "/api/projects/"+project+"/service-accounts/"+account+"/secrets/"+secret, nil, nil)
	if got.status != http.StatusNoContent {
		b.t.Fatalf("revoke a secret = %d %s", got.status, got.body)
	}
}

func TestOwnerCreatesAServiceAccountWithItsFirstSecret(t *testing.T) {
	_, owner, _, _ := startWithMember(t, "sales")
	if got := owner.open(accountsOfSales); strings.TrimSpace(got.body) != "[]" {
		t.Errorf("without a service account, the list = %s", got.body)
	}
	before := time.Now().Add(-time.Minute)
	created := owner.createAccount("sales", "spark")
	account := created.Account
	if account.Name != "spark" || !account.Enabled || account.CreatedAt.Before(before) || account.CreatedAt.After(time.Now().Add(time.Minute)) {
		t.Errorf("created %+v", account)
	}
	if len(created.Secret) < 26 {
		t.Errorf("the secret %q can be guessed", created.Secret)
	}
	if len(account.Secrets) != 1 || !strings.HasSuffix(created.Secret, account.Secrets[0].Ending) || len(account.Secrets[0].Ending) != 4 {
		t.Errorf("secrets = %+v of %q", account.Secrets, created.Secret)
	}
	if account.Secrets[0].LastUsedAt != nil {
		t.Errorf("a new secret was used at %s", account.Secrets[0].LastUsedAt)
	}

	owner.createAccount("sales", "loader")
	names := []string{}
	for _, one := range owner.accounts("sales") {
		names = append(names, one.Name)
	}
	if !slices.Equal(names, []string{"loader", "spark"}) {
		t.Errorf("listed %q", names)
	}
}

func TestSecretIsShownOnce(t *testing.T) {
	_, owner, _, _ := startWithMember(t, "sales")
	first := owner.createAccount("sales", "spark")
	second := owner.createSecret("sales", first.Account.ID)
	if first.Secret == second.Secret {
		t.Error("both secrets are the same")
	}
	changed := owner.call("PATCH", accountsOfSales+"/"+first.Account.ID, input{"enabled": true}, nil)
	for what, body := range map[string]string{"the list": owner.open(accountsOfSales).body, "a change": changed.body} {
		if !strings.Contains(body, first.Account.ID) || strings.Contains(body, first.Secret) || strings.Contains(body, second.Secret) {
			t.Errorf("%s = %s", what, body)
		}
	}
}

func TestServiceAccountNameFollowsItsRules(t *testing.T) {
	_, owner, _, _ := startWithMember(t, "sales")
	good := []string{"a", "spark_4", "a" + strings.Repeat("9", 39)}
	for _, name := range good {
		owner.createAccount("sales", name)
	}
	for _, name := range []string{"", " ", "Spark", "4spark", "_spark", "spark-4", "spark 4", "spark\n", "é", "a" + strings.Repeat("9", 40)} {
		mustBe(t, owner.tryAccount("sales", name), 422, "1 to 40 lowercase", "name")
	}
	if got := owner.accounts("sales"); len(got) != len(good) {
		t.Errorf("%d service accounts, want %d", len(got), len(good))
	}
}

func TestServiceAccountNameIsUniqueInItsProject(t *testing.T) {
	platform, owner, _, _ := startWithMember(t, "sales")
	platform.signIn(t, citra).create("marketing", "ana@example.test")
	first := owner.createAccount("sales", "spark")
	owner.createAccount("marketing", "spark")
	mustBe(t, owner.tryAccount("sales", "spark"), 409, "another service account", "name")

	owner.deleteAccount("sales", first.Account.ID)
	if again := owner.createAccount("sales", "spark"); again.Account.ID == first.Account.ID {
		t.Error("a new account has the id of the deleted one")
	}
}

func TestServiceAccountHasAtMostTwoSecrets(t *testing.T) {
	_, owner, _, _ := startWithMember(t, "sales")
	account := owner.createAccount("sales", "spark").Account
	second := owner.createSecret("sales", account.ID).Account
	mustBe(t, owner.trySecret("sales", account.ID), 409, "at most two", "")

	owner.revoke("sales", account.ID, account.Secrets[0].ID)
	if got := owner.account("sales", account.ID).Secrets; len(got) != 1 || got[0].ID != second.Secrets[1].ID {
		t.Errorf("after revoking the first, secrets = %+v", got)
	}
	// Every request sees one secret, and only one of them may add the second.
	statuses := make([]int, 5)
	var requests sync.WaitGroup
	for i := range statuses {
		requests.Go(func() { statuses[i] = owner.trySecret("sales", account.ID).status })
	}
	requests.Wait()
	slices.Sort(statuses)
	if !slices.Equal(statuses, []int{201, 409, 409, 409, 409}) {
		t.Errorf("statuses = %v", statuses)
	}
}

func TestOwnerDisablesAndEnablesAServiceAccount(t *testing.T) {
	_, owner, _, _ := startWithMember(t, "sales")
	account := owner.createAccount("sales", "spark").Account
	other := owner.createAccount("sales", "loader").Account
	for _, enabled := range []bool{false, false, true} {
		if got := owner.enableAccount("sales", account.ID, enabled); got.Enabled != enabled || got.Name != "spark" {
			t.Errorf("enabled = %t gives %+v", enabled, got)
		}
		if got := owner.account("sales", account.ID).Enabled; got != enabled {
			t.Errorf("listed as enabled = %t, want %t", got, enabled)
		}
		if !owner.account("sales", other.ID).Enabled {
			t.Error("the other account is disabled")
		}
	}
	if got := owner.call("PATCH", accountsOfSales+"/"+account.ID, input{}, nil); got.status != 422 {
		t.Errorf("a change without enabled = %d %s", got.status, got.body)
	}
}

// Every request about the service accounts of a project.
func accountRequests(b *browser, project, account, secret string) map[string]page {
	path := "/api/projects/" + project + "/service-accounts"
	return map[string]page{
		"list":            b.open(path),
		"create":          b.tryAccount(project, "other"),
		"disable":         b.call("PATCH", path+"/"+account, input{"enabled": false}, nil),
		"create a secret": b.trySecret(project, account),
		"revoke a secret": b.call("DELETE", path+"/"+account+"/secrets/"+secret, nil, nil),
		"delete":          b.call("DELETE", path+"/"+account, nil, nil),
	}
}

func TestOnlyOwnersManageServiceAccounts(t *testing.T) {
	platform, owner, member, _ := startWithMember(t, "sales")
	account := owner.createAccount("sales", "spark").Account

	for what, got := range accountRequests(member, "sales", account.ID, account.Secrets[0].ID) {
		t.Run("a member may not "+what, func(t *testing.T) { mustBe(t, got, 403, "only owners", "") })
	}
	for who, browser := range map[string]*browser{"a platform admin": platform.signIn(t, citra), "another user": platform.signIn(t, eko)} {
		for what, got := range accountRequests(browser, "sales", account.ID, account.Secrets[0].ID) {
			t.Run("for "+who+" there is no project to "+what, func(t *testing.T) { mustBe(t, got, 404, "no such project", "") })
		}
	}
	if got := owner.accounts("sales"); len(got) != 1 || !got[0].Enabled || len(got[0].Secrets) != 1 {
		t.Errorf("service accounts = %+v", got)
	}
}

func TestOwnerManagesOnlyServiceAccountsOfTheirProject(t *testing.T) {
	platform, owner, _, _ := startWithMember(t, "sales")
	platform.signIn(t, citra).create("marketing", "budi@example.test")
	other := platform.signIn(t, budi)
	account := owner.createAccount("sales", "spark").Account
	own := other.createAccount("marketing", "spark").Account
	path := "/api/projects/marketing/service-accounts/"

	if got := other.accounts("marketing"); len(got) != 1 || got[0].ID != own.ID || len(got[0].Secrets) != 1 {
		t.Errorf("service accounts = %+v", got)
	}
	mustBe(t, other.call("PATCH", path+account.ID, input{"enabled": false}, nil), 404, "no such service account", "")
	mustBe(t, other.call("DELETE", path+account.ID, nil, nil), 404, "no such service account", "")
	mustBe(t, other.trySecret("marketing", account.ID), 404, "no such service account", "")
	for _, of := range []string{account.ID, own.ID} {
		mustBe(t, other.call("DELETE", path+of+"/secrets/"+account.Secrets[0].ID, nil, nil), 404, "no such secret", "")
	}
	if got := owner.account("sales", account.ID); !got.Enabled || len(got.Secrets) != 1 {
		t.Errorf("the account of the other project = %+v", got)
	}
}

func (b *browser) tryGrantTo(kind, project, id, level, object string) page {
	b.t.Helper()
	return b.call("POST", "/api/projects/"+project+"/grants",
		input{"principal": input{"kind": kind, "id": id}, "level": level, "object": object}, nil)
}

func (b *browser) giveAccount(project, account, level, object string) {
	b.t.Helper()
	if got := b.tryGrantTo("service_account", project, account, level, object); got.status != http.StatusOK {
		b.t.Fatalf("give %s on %s = %d %s", level, object, got.status, got.body)
	}
}

func TestServiceAccountTakesGrants(t *testing.T) {
	_, owner, member, budi := startWithMember(t, "sales")
	account := owner.createAccount("sales", "spark").Account
	owner.mustHaveGrants("sales")

	owner.giveAccount("sales", account.ID, "read", "lake")
	owner.giveAccount("sales", account.ID, "write", "lake")
	owner.give("sales", budi, "read", "lake.raw")
	owner.mustHaveGrants("sales", "Budi Santoso read lake.raw waiting", "spark write lake waiting")
	member.mustHaveGrants("sales", "Budi Santoso read lake.raw waiting", "spark write lake waiting")
	for _, one := range owner.grants("sales") {
		if one.Object == "lake" && (one.Principal.Kind != "service_account" || one.Principal.ID != account.ID || one.Principal.Email != "") {
			t.Errorf("the principal = %+v", one.Principal)
		}
	}

	for _, one := range owner.grants("sales") {
		if one.Principal.ID == account.ID {
			owner.mustTake("sales", one.ID)
		}
	}
	owner.mustHaveGrants("sales", "Budi Santoso read lake.raw waiting")
}

func TestGrantGoesToAPrincipalOfItsKindInItsProject(t *testing.T) {
	platform, owner, _, budi := startWithMember(t, "sales")
	platform.signIn(t, citra).create("marketing", "ana@example.test")
	account := owner.createAccount("sales", "spark").Account.ID
	elsewhere := owner.createAccount("marketing", "spark").Account.ID

	for _, to := range []struct{ kind, id string }{
		{"service_account", elsewhere}, {"service_account", budi}, {"user", account},
		{"service_account", "00000000-0000-0000-0000-000000000000"},
	} {
		mustBe(t, owner.tryGrantTo(to.kind, "sales", to.id, "read", "lake"), 422, "goes to a member or a service account", "principal")
	}
	owner.mustHaveGrants("sales")
}

func TestDeletedServiceAccountLosesItsGrants(t *testing.T) {
	_, owner, _, budi := startWithMember(t, "sales")
	spark, loader := owner.createAccount("sales", "spark").Account.ID, owner.createAccount("sales", "loader").Account.ID
	owner.giveAccount("sales", spark, "read", "lake")
	owner.giveAccount("sales", spark, "write", "lake.raw")
	owner.giveAccount("sales", loader, "read", "lake")
	owner.give("sales", budi, "read", "lake")

	owner.deleteAccount("sales", spark)
	owner.mustHaveGrants("sales", "Budi Santoso read lake waiting", "loader read lake waiting")
	mustBe(t, owner.call("DELETE", accountsOfSales+"/"+spark, nil, nil), 404, "no such service account", "")
	owner.createAccount("sales", "spark")
	owner.mustHaveGrants("sales", "Budi Santoso read lake waiting", "loader read lake waiting")
}
