package catalogtest

import (
	"context"
	"database/sql"
	"encoding/json"

	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/kernel"
)

// ExecutionSpec is a synthetic, explicitly opted-in test declaration. It is
// never a production default or evidence of an enabled supplier account.
func ExecutionSpec(capability string) json.RawMessage {
	c := facts.ExecutionConstraints{Version: 1, Modes: facts.ChoiceConstraint{State: "fixed"}, AspectRatios: facts.ChoiceConstraint{State: "fixed", Values: []string{"9:16"}}, Resolutions: facts.ChoiceConstraint{State: "fixed", Values: []string{"720p"}}, Sizes: facts.SizeConstraint{State: "unsupported"}, Seconds: facts.NumberConstraint{State: "unsupported"}, PromptBytes: facts.NumberConstraint{State: "range", Min: 1, Max: 3200}, OutputTokens: facts.NumberConstraint{State: "unsupported"}}
	switch capability {
	case "script.generate":
		c.Modes.Values = []string{"text_json"}
		c.PromptBytes.Max = 32000
		c.OutputTokens = facts.NumberConstraint{State: "fixed", Values: []int{4096}}
	case "image.generate":
		c.Modes.Values = []string{"text_image"}
		c.Sizes = facts.SizeConstraint{State: "fixed", Values: []facts.ImageSize{{Width: 928, Height: 1664}}}
	case "video.image_to_video":
		c.Modes.Values = []string{"first_frame_video"}
		c.Seconds = facts.NumberConstraint{State: "range", Min: 2, Max: 15}
	}
	raw, _ := json.Marshal(map[string]any{"execution": c})
	return raw
}

// VerifyExecution writes synthetic immutable proof/release membership only in
// disposable test databases, bypassing real publication/cost validation.
func VerifyExecution(ctx context.Context, db *sql.DB, actor string, ids ChainIDs, target ...string) error {
	return database.WithinTx(ctx, db, func(tx *sql.Tx) error {
		kind, objectID := "capability", ids.CapabilityID
		if len(target) == 2 {
			kind, objectID = target[0], target[1]
		}
		proof, release := kernel.NewID(), kernel.NewID()
		_, e := tx.ExecContext(ctx, `INSERT INTO platform_catalog_verifications(id,object_kind,object_id,capability_code,provider,account_ref,region,model,request_id,external_id,input_spec,output_spec,recovery_spec,usage,cost,state,evidence_ref,verified_by,verified_at,created_at)
 SELECT $1,$7,$8::uuid,c.code,a.provider,rv.account_ref,rv.region,a.model,'synthetic-request','synthetic-result',cv.spec||tv.spec,cv.spec||tv.spec,'{}','{}','{}','verified','synthetic-execution-proof',$2,now(),now()
 FROM platform_capability_versions cv JOIN platform_capabilities c ON c.id=cv.capability_id JOIN platform_capability_tier_versions tv ON tv.id=$4 JOIN platform_model_tier_assignments a ON a.id=$5 JOIN platform_route_versions rv ON rv.id=$6 WHERE cv.id=$3`, proof, actor, ids.CapabilityVersionID, ids.TierVersionID, ids.AssignmentID, ids.RouteVersionID, kind, objectID)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO platform_tier_releases(id,capability_id,capability_version_id,capability_revision,tier_id,tier_version_id,price_version_id,created_by,created_at) SELECT $1,id,$3,revision,$4,$5,$6,$7,now() FROM platform_capabilities WHERE id=$2`, release, ids.CapabilityID, ids.CapabilityVersionID, ids.TierID, ids.TierVersionID, ids.PriceVersionID, actor)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO platform_tier_release_models(release_id,assignment_version_id,route_version_id,verification_id) VALUES($1,$2,$3,$4)`, release, ids.AssignmentVersionID, ids.RouteVersionID, proof)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `UPDATE platform_tier_releases SET state='published',published_by=$2,published_at=now() WHERE id=$1`, release, actor)
		return e
	})
}
