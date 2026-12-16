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

// HetznerDailySnapshot is one UTC day's resource counts and estimated monthly
// cost (EUR net) of a Hetzner Cloud connection, kept for trend charts. There
// is one row per connection and day; taking it again replaces the row.
type HetznerDailySnapshot struct {
	ent.Schema
}

func (HetznerDailySnapshot) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "hetzner_daily_snapshots"}}
}

func (HetznerDailySnapshot) Fields() []ent.Field {
	return []ent.Field{
		field.String("connection_id").Immutable(),
		field.String("user_id").Immutable(),
		// day is the UTC day, YYYY-MM-DD.
		field.String("day").Immutable(),
		field.Time("captured_at"),
		field.Int("servers"),
		field.Int("volumes"),
		field.Int("snapshots"),
		field.Int("load_balancers"),
		field.Int("primary_ips"),
		field.Int("floating_ips"),
		field.Float("total_eur_net"),
		field.Float("servers_eur_net"),
		field.Float("backups_eur_net"),
		field.Float("primary_ipv4_eur_net"),
		field.Float("volumes_eur_net"),
		field.Float("snapshots_eur_net"),
		field.Float("load_balancers_eur_net"),
		field.Float("floating_ips_eur_net"),
		field.Int64("outgoing_traffic_bytes"),
	}
}

func (HetznerDailySnapshot) Indexes() []ent.Index {
	return []ent.Index{
		// Upsert key: one snapshot per (Connection, day).
		index.Fields("connection_id", "day").Unique(),
		index.Fields("user_id", "connection_id"),
	}
}

// HetznerInspectionState is what the background inspection remembers about a
// connection between two runs, to alert on changes rather than on states.
type HetznerInspectionState struct {
	ent.Schema
}

func (HetznerInspectionState) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "hetzner_inspection_states"}}
}

func (HetznerInspectionState) Fields() []ent.Field {
	return []ent.Field{
		field.String("connection_id").Immutable().Unique(),
		field.String("user_id").Immutable(),
		// server_statuses maps server id to the status seen last run.
		field.JSON("server_statuses", map[string]string{}).Optional(),
		// lb_health maps load balancer id to "healthy" or "unhealthy".
		field.JSON("lb_health", map[string]string{}).Optional(),
		// idle_since maps "<kind>:<id>" of an idle paid resource to the UTC
		// day it was first seen idle.
		field.JSON("idle_since", map[string]string{}).Optional(),
		field.Time("inspected_at"),
	}
}
