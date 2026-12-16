package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// HetznerResourceOperation is one change to a Hetzner Cloud resource started
// from Neo Box (or by its snapshot scheduler). Like the Cloudflare operation
// logs it is stored before the change is sent and finished with the outcome.
// requested_summary, before and after never hold credentials.
type HetznerResourceOperation struct {
	ent.Schema
}

func (HetznerResourceOperation) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "hetzner_resource_operations"}}
}

func (HetznerResourceOperation) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("user_id").Immutable(),
		field.String("connection_id").Immutable(),
		field.String("resource_kind").Immutable(),
		// resource_id and resource_name are filled in when the change
		// created the resource (a new SSH key).
		field.String("resource_id").Default(""),
		field.String("resource_name").Default(""),
		field.String("action").Immutable(),
		field.String("requested_summary").Default("").Immutable(),
		field.JSON("before", map[string]string{}).Optional().Immutable(),
		field.JSON("after", map[string]string{}).Optional(),
		// hetzner_action_id holds the id(s) of the Hetzner action(s) the
		// change started, comma separated.
		field.String("hetzner_action_id").Default(""),
		field.String("status"),
		field.String("error").Default(""),
		field.String("actor_id").Immutable(),
		field.String("actor_name").Default("").Immutable(),
		field.Time("created_at").Immutable(),
		field.Time("finished_at").Optional().Nillable(),
	}
}

func (HetznerResourceOperation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "connection_id", "created_at"),
		index.Fields("connection_id"),
	}
}

// HetznerSnapshotPolicy schedules snapshots of one server.
type HetznerSnapshotPolicy struct {
	ent.Schema
}

func (HetznerSnapshotPolicy) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "hetzner_snapshot_policies"}}
}

func (HetznerSnapshotPolicy) Fields() []ent.Field {
	return []ent.Field{
		field.String("connection_id").Immutable(),
		field.String("server_id").Immutable(),
		field.String("user_id").Immutable(),
		field.Bool("enabled"),
		field.String("cron_expr"),
		field.Int("retention_count"),
		field.String("description_prefix").Default(""),
		field.Time("last_run_at").Optional().Nillable(),
		field.String("last_status").Default(""),
		field.String("last_error").Default(""),
		field.Time("updated_at"),
	}
}

func (HetznerSnapshotPolicy) Indexes() []ent.Index {
	return []ent.Index{
		// Upsert key: one policy per (Connection, server).
		index.Fields("connection_id", "server_id").Unique(),
		index.Fields("user_id", "connection_id"),
	}
}
