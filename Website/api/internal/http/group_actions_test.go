package httpapi

import(
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/control"
	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"
	"pibot/shared/testkit"
)

func TestGroupOperationsAPI(t *testing.T){
	pool:=testkit.Postgres(t);ctx:=t.Context()
	if _,err:=pool.Exec(ctx,`INSERT INTO tenants(id,name,email) VALUES('a','a','a@example.test'),('b','b','b@example.test')`);err!=nil{t.Fatal(err)}
	repo:=tenant.NewPostgresRepository(pool)
	for i,id:=range []string{"a","b"}{
		if err:=repo.CreateBot(ctx,tenant.Bot{ID:id,TenantID:id,Label:id,Status:bot.StatusConnected,WAJID:"620000000"+strconv.Itoa(i+1)+"@s.whatsapp.net"},tenant.AccessPolicy{BotID:id,TenantID:id,PublicFeatures:true,GroupEnabled:true});err!=nil{t.Fatal(err)}
	}
	if _,err:=pool.Exec(ctx,`INSERT INTO bot_groups(bot_id,tenant_id,group_jid,subject,registered,active) VALUES ('a','a','123456@g.us','Group',TRUE,TRUE),('b','b','654321@g.us','Outside',TRUE,TRUE)`);err!=nil{t.Fatal(err)}
	if err:=repo.CreateWebSession(ctx,hashToken("group-test"),"a",time.Now().Add(time.Hour));err!=nil{t.Fatal(err)}
	mb:=bus.NewMemoryBus();store:=messaging.NewStore(pool,mb)
	api:=NewRouterWithOptions(RouterOptions{Pool:pool,Repo:repo,Control:control.NewService(repo,mb),Bus:mb})
	call:=func(method,path,body string,status int)map[string]any{
		t.Helper();req:=httptest.NewRequest(method,path,strings.NewReader(body));req.AddCookie(&http.Cookie{Name:sessionCookieName,Value:"group-test"});req.Header.Set("Content-Type","application/json")
		w:=httptest.NewRecorder();api.ServeHTTP(w,req);if w.Code!=status{t.Fatalf("%s %s got %d %s",method,path,w.Code,w.Body.String())};var m map[string]any;if err:=json.Unmarshal(w.Body.Bytes(),&m);err!=nil{t.Fatal(err)};return m
	}
	base:="/api/bots/a/groups/123456@g.us"
	item:=call("POST",base+"/actions",`{"action":"invite","idempotencyKey":"api"}`,202)
	id:=item["id"].(string)
	call("GET","/api/bots/b/group-actions/"+id,"",403)
	job,err:=store.ClaimGroupAction(ctx,"a","a","fixture");if err!=nil{t.Fatal(err)}
	if _,err=store.FinishGroupAction(ctx,job,messaging.Sent,map[string]string{"link":"https://chat.whatsapp.com/fixture"},"");err!=nil{t.Fatal(err)}
	resp:=call("GET","/api/bots/a/group-actions/"+id,"",200)
	if resp["action"].(map[string]any)["status"]!="sent"{t.Fatalf("result: %v",resp)}
	s:=call("POST",base+"/schedules",`{"action":"close","time":"1m","frequency":"daily"}`,201)["schedule"].(map[string]any)
	call("DELETE",base+"/schedules/"+s["id"].(string),"",200)
	if err=repo.SyncGroupMembers(ctx,"a","a","123456@g.us",[]tenant.GroupMember{{JID:"62812345@s.whatsapp.net",NativeJID:"345678@lid",Role:"member",Name:"Member"}});err!=nil{t.Fatal(err)}
	if err=repo.RecordBotMetricsBatch(ctx,[]tenant.BotMetricsDelta{{BotID:"a",TenantID:"a",GroupMembers:[]tenant.GroupMemberDelta{{GroupJID:"123456@g.us",MemberJID:"345678@lid",Day:time.Now().UTC().Format("2006-01-02"),Messages:5,Commands:2,LastSeen:time.Now()}}}});err!=nil{t.Fatal(err)}
	resp=call("GET",base+"/members?days=30","",200)
	members:=resp["members"].([]any);if len(members)!=1||members[0].(map[string]any)["messages"]!=float64(5){t.Fatalf("members: %v",resp)}
	report,err:=repo.CreateGroupReport(ctx,"a","a","123456@g.us","62899999","62812345","msg-id","spam");if err!=nil{t.Fatal(err)}
	resp=call("GET",base+"/reports","",200);if len(resp["reports"].([]any))!=1{t.Fatalf("report: %v",resp)}
	call("PATCH",base+"/reports/"+strconv.FormatInt(report.ID,10),`{"decision":"warn"}`,200)
	warnings,err:=repo.ListGroupWarnings(ctx,"a","123456@g.us","62812345@s.whatsapp.net");if err!=nil||len(warnings)!=1{t.Fatalf("warning %v %v",warnings,err)}
	call("PATCH",base+"/members/62812345/mute",`{"minutes":10}`,200)
	rules,err:=repo.GetRuntimeRules(ctx,"a","a");if err!=nil||!rules.MemberMuted("123456@g.us","62812345",time.Now()){t.Fatalf("mute: %v %v",rules,err)}
	asset,err:=store.SaveMedia(ctx,"a","a","fixture.png","image/png",[]byte{1,2,3});if err!=nil{t.Fatal(err)}
	call("POST","/api/bot/action",`{"action":"groupnotes_save","sessionId":"a","params":{"groupJid":"123456@g.us","keyword":"photo","replyText":"photo","mediaId":"`+asset.ID+`","mediaType":"image","matchType":"trigger","minRole":"all","cooldownSec":10}}`,200)
	if _,err=pool.Exec(ctx,`UPDATE bot_media_assets SET expires_at=NOW()-INTERVAL '1 day' WHERE id=$1`,asset.ID);err!=nil{t.Fatal(err)}
	if err=store.PruneExpiredMedia(ctx);err!=nil{t.Fatal(err)}
	if _,err=store.GetMedia(ctx,"a","a",asset.ID);err!=nil{t.Fatalf("pinned asset: %v",err)}
	call("POST","/api/bot/action",`{"action":"adduser","sessionId":"a","params":{"target":"62812345","tier":"pro","duration":"30d","note":"fixture"}}`,200)
	call("POST","/api/bot/action",`{"action":"setlimit","sessionId":"a","params":{"target":"62812345","limit":9}}`,200)
	resp=call("POST","/api/bot/action",`{"action":"user_info","sessionId":"a","params":{"target":"62812345"}}`,200);if resp["limit"]!=float64(9){t.Fatalf("contact quota: %v",resp)}
}
