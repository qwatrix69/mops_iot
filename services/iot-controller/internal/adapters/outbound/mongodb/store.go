package mongodb

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/qwatrix69/mops_iot/services/iot-controller/internal/application"
	"github.com/qwatrix69/mops_iot/services/iot-controller/internal/domain"
)

type Store struct {
	streams, packets, outbox *mongo.Collection
}

func (s *Store) Backlog(ctx context.Context) (float64, error) {
	n, err := s.outbox.CountDocuments(ctx, bson.M{}, options.Count().SetHint("_id_"))
	return float64(n), err
}

type document struct {
	ID           string             `bson:"_id"`
	PacketID     string             `bson:"packetId"`
	Device       string             `bson:"deviceId"`
	MeasuredAt   string             `bson:"measuredAt"`
	Measurements map[string]float64 `bson:"measurements"`
	Sequence     int64              `bson:"sequence"`
	AcceptedAt   time.Time          `bson:"acceptedAt"`
}

func (d document) event() domain.AcceptedPacket {
	return domain.AcceptedPacket{Packet: domain.Packet{ID: d.PacketID, Device: d.Device, MeasuredAt: d.MeasuredAt, Measurements: d.Measurements}, Sequence: d.Sequence, AcceptedAt: d.AcceptedAt.UTC()}
}

func New(ctx context.Context, db *mongo.Database) (*Store, error) {
	s := &Store{db.Collection("device_streams"), db.Collection("packets"), db.Collection("outbox")}
	_, err := s.packets.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "deviceId", Value: 1}, {Key: "sequence", Value: 1}}, Options: options.Index().SetUnique(true)})
	if err != nil {
		return nil, err
	}
	_, err = s.outbox.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: order()})
	if err != nil {
		return nil, err
	}
	// Create the stream collection before concurrent first transactions.
	if err = db.CreateCollection(ctx, "device_streams"); err != nil {
		var command mongo.CommandError
		if !errors.As(err, &command) || command.Code != 48 {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) Accept(ctx context.Context, p domain.Packet, now time.Time) (application.Receipt, error) {
	session, err := s.packets.Database().Client().StartSession()
	if err != nil {
		return application.Receipt{}, err
	}
	defer session.EndSession(ctx)
	// Competing inserts for a new stream or the same packet may fail with E11000.
	// Re-read in a new transaction so the winner's receipt becomes visible.
	for attempt := 0; attempt < 5; attempt++ {
		result, err := session.WithTransaction(ctx, func(tx context.Context) (any, error) {
			return s.accept(tx, p, now)
		})
		if mongo.IsDuplicateKeyError(err) {
			continue
		}
		if err != nil {
			return application.Receipt{}, err
		}
		return result.(application.Receipt), nil
	}
	return application.Receipt{}, errors.New("concurrent insert retry limit reached")
}

func (s *Store) accept(ctx context.Context, p domain.Packet, now time.Time) (application.Receipt, error) {
	var empty application.Receipt
	var existing document
	err := s.packets.FindOne(ctx, bson.M{"_id": p.ID}).Decode(&existing)
	if err == nil {
		if !existing.event().Packet.Equal(p) {
			return empty, domain.ErrConflict
		}
		return application.Receipt{Sequence: existing.Sequence, Duplicate: true}, nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return empty, err
	}
	var progress struct {
		Last int64 `bson:"lastSequence"`
	}
	// FindOneAndUpdate returns the previous value. A first upsert has no predecessor.
	err = s.streams.FindOneAndUpdate(ctx, bson.M{"_id": p.Device}, bson.M{"$inc": bson.M{"lastSequence": int64(1)}}, options.FindOneAndUpdate().SetUpsert(true)).Decode(&progress)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return empty, err
	}
	stream := domain.DeviceStream{Device: p.Device, Last: progress.Last}
	event, err := stream.Accept(p, now)
	if err != nil {
		return empty, err
	}
	doc := document{ID: p.ID, PacketID: p.ID, Device: p.Device, MeasuredAt: p.MeasuredAt, Measurements: p.Measurements, Sequence: event.Sequence, AcceptedAt: event.AcceptedAt}
	if _, err = s.packets.InsertOne(ctx, doc); err != nil {
		return empty, err
	}
	if _, err = s.outbox.InsertOne(ctx, doc); err != nil {
		return empty, err
	}
	return application.Receipt{Sequence: event.Sequence}, nil
}

func order() bson.D {
	return bson.D{{Key: "acceptedAt", Value: 1}, {Key: "deviceId", Value: 1}, {Key: "sequence", Value: 1}}
}

func (s *Store) Pending(ctx context.Context, limit int) ([]domain.AcceptedPacket, error) {
	if limit <= 0 {
		return nil, errors.New("invalid batch size")
	}
	cur, err := s.outbox.Find(ctx, bson.M{}, options.Find().SetSort(order()).SetLimit(int64(limit)))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var events []domain.AcceptedPacket
	for cur.Next(ctx) {
		var doc document
		if err := cur.Decode(&doc); err != nil {
			return nil, err
		}
		events = append(events, doc.event())
	}
	return events, cur.Err()
}

// The outbox holds only pending deliveries. The original packet remains in packets.
func (s *Store) MarkSent(ctx context.Context, id string) error {
	_, err := s.outbox.DeleteOne(ctx, bson.M{"_id": id})
	return err
}
