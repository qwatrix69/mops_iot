package mongodb

import (
	"context"
	"errors"
	"slices"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/domain"
)

type definition struct {
	ID        domain.RuleID   `bson:"ruleId"`
	Device    domain.DeviceID `bson:"deviceId"`
	Field     string          `bson:"field"`
	Threshold float64         `bson:"threshold"`
	Required  uint64          `bson:"required"`
}

func definitions(rules []domain.Rule) []definition {
	out := make([]definition, 0, len(rules))
	for _, r := range rules {
		out = append(out, definition{r.ID(), r.Device(), r.Field(), r.Threshold(), r.Required()})
	}
	slices.SortFunc(out, func(a, b definition) int { return strings.Compare(string(a.ID), string(b.ID)) })
	return out
}

var ErrCatalogMismatch = errors.New("rule catalog differs from saved configuration; restore the original rules or start a separate stream")

// BindCatalog associates this database with one immutable, order-independent
// rule set. Concurrent initializers compare against the same winning document.
func (s *Store) BindCatalog(ctx context.Context, rules []domain.Rule, adoptLegacy bool) error {
	coll := s.states.Database().Collection("rule_catalog")
	key := bson.M{"_id": "active"}
	want := definitions(rules)
	var saved struct {
		Rules []definition `bson:"rules"`
	}
	err := coll.FindOne(ctx, key).Decode(&saved)
	if errors.Is(err, mongo.ErrNoDocuments) {
		if !adoptLegacy {
			for _, c := range []*mongo.Collection{s.states, s.pending} {
				err := c.FindOne(ctx, bson.M{}).Err()
				if err == nil {
					return errors.New("unversioned rule state: verify the original rules before using -adopt-legacy-rules")
				}
				if !errors.Is(err, mongo.ErrNoDocuments) {
					return err
				}
			}
		}
		opts := options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)
		err = coll.FindOneAndUpdate(ctx, key, bson.M{"$setOnInsert": bson.M{"rules": want}}, opts).Decode(&saved)
	}
	if err != nil {
		return err
	}
	if !slices.Equal(saved.Rules, want) {
		return ErrCatalogMismatch
	}
	return nil
}
