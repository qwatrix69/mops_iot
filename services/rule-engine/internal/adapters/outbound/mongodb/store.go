package mongodb

import (
	"context"
	"errors"
	"maps"

	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/application"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/domain"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type Store struct {
	states, alerts, pending *mongo.Collection
}

func New(ctx context.Context, db *mongo.Database) (*Store, error) {
	s := &Store{db.Collection("rule_evaluations"), db.Collection("alerts"), db.Collection("pending_packets")}
	for _, idx := range []struct {
		collection    *mongo.Collection
		first, second string
	}{
		{s.states, "deviceId", "ruleId"}, {s.alerts, "ruleId", "packetId"}, {s.pending, "deviceId", "sequence"},
	} {
		_, err := idx.collection.Indexes().CreateOne(ctx, mongo.IndexModel{
			Keys: bson.D{{Key: idx.first, Value: 1}, {Key: idx.second, Value: 1}}, Options: options.Index().SetUnique(true)})
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) Load(ctx context.Context, r domain.Rule) (domain.RuleEvaluation, error) {
	var doc struct {
		Last   uint64 `bson:"lastSequence"`
		Streak uint64 `bson:"streak"`
	}
	err := s.states.FindOne(ctx, bson.M{"ruleId": r.ID(), "deviceId": r.Device()}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return r.Start(), nil
	}
	if err != nil {
		return domain.RuleEvaluation{}, err
	}
	return r.Restore(doc.Last, doc.Streak)
}

func (s *Store) Commit(ctx context.Context, expected uint64, next domain.RuleEvaluation, a *application.Alert) error {
	r := next.Rule()
	if r.ID() == "" || next.LastSequence() != expected+1 {
		return errors.New("invalid transition")
	}
	if a != nil && (a.Device != r.Device() || a.RuleID != r.ID() || a.Sequence != next.LastSequence()) {
		return errors.New("mismatched alert")
	}
	session, err := s.states.Database().Client().StartSession()
	if err != nil {
		return err
	}
	defer session.EndSession(ctx)
	_, err = session.WithTransaction(ctx, func(tx context.Context) (any, error) {
		filter := bson.M{"deviceId": r.Device(), "ruleId": r.ID(), "lastSequence": expected}
		update := bson.M{"$set": bson.M{"lastSequence": next.LastSequence(), "streak": next.Streak()}}
		result, err := s.states.UpdateOne(tx, filter, update, options.UpdateOne().SetUpsert(expected == 0))
		if mongo.IsDuplicateKeyError(err) {
			return nil, application.ErrConcurrentChange
		}
		if err != nil {
			return nil, err
		}
		if result.MatchedCount+result.UpsertedCount == 0 {
			return nil, application.ErrConcurrentChange
		}
		if a == nil {
			return nil, nil
		}
		return s.alerts.InsertOne(tx, bson.M{
			"ruleId": a.RuleID, "deviceId": a.Device, "packetId": a.PacketID, "sequence": a.Sequence,
			"field": a.Field, "value": a.Value, "triggeredAt": a.TriggeredAt,
		})
	})
	return err
}

type buffered struct {
	Device       domain.DeviceID    `bson:"deviceId"`
	Packet       string             `bson:"packetId"`
	Sequence     uint64             `bson:"sequence"`
	Measurements map[string]float64 `bson:"measurements"`
}

func (s *Store) Put(ctx context.Context, p domain.Reading) error {
	doc := buffered{p.Device, p.PacketID, p.Sequence, p.Measurements}
	_, err := s.pending.InsertOne(ctx, doc)
	if !mongo.IsDuplicateKeyError(err) {
		return err
	}
	var old buffered
	err = s.pending.FindOne(ctx, bson.M{"deviceId": p.Device, "sequence": p.Sequence}).Decode(&old)
	if err != nil {
		return err
	}
	if old.Packet != p.PacketID || !maps.Equal(old.Measurements, p.Measurements) {
		return errors.New("conflicting buffered packet")
	}
	return nil
}

func (s *Store) Devices(ctx context.Context) ([]domain.DeviceID, error) {
	var ids []domain.DeviceID
	err := s.pending.Distinct(ctx, "deviceId", bson.M{}).Decode(&ids)
	return ids, err
}

func (s *Store) List(ctx context.Context, id domain.DeviceID) ([]domain.Reading, error) {
	cur, err := s.pending.Find(ctx, bson.M{"deviceId": id}, options.Find().SetSort(bson.D{{Key: "sequence", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var out []domain.Reading
	for cur.Next(ctx) {
		var b buffered
		if err := cur.Decode(&b); err != nil {
			return nil, err
		}
		out = append(out, domain.Reading{Device: b.Device, PacketID: b.Packet, Sequence: b.Sequence, Measurements: b.Measurements})
	}
	return out, cur.Err()
}

func (s *Store) Remove(ctx context.Context, id domain.DeviceID, sequence uint64) error {
	_, err := s.pending.DeleteOne(ctx, bson.M{"deviceId": id, "sequence": sequence})
	return err
}
