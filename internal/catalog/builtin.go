package catalog

// BuiltinPods returns the default Kubernetes Pod table. It mirrors:
//
//	CREATE TABLE pod (
//	  name        STRING FIELD metadata.name,
//	  namespace   STRING FIELD metadata.namespace,
//	  labels      MAP    FIELD metadata.labels,
//	  annotations MAP    FIELD metadata.annotations,
//	  created_at  TIME   FIELD metadata.creationTimestamp,
//	  status      STRING FIELD status.phase,
//	  node        STRING FIELD spec.nodeName,
//	  pod_ip      STRING FIELD status.podIP
//	)
//	SETTINGS (
//	  resource = 'pods',
//	  api_version = 'v1',
//	  namespace_scoped = true
//	);
func BuiltinPods() TableSpec {
	return builtinPods("pod")
}

func BuiltinPodsAlias() TableSpec {
	return builtinPods("pods")
}

func builtinPods(name string) TableSpec {
	return TableSpec{
		Name:            name,
		Resource:        "pods",
		APIVersion:      "v1",
		NamespaceScoped: true,
		Columns: []ColumnSpec{
			{Name: "name", Type: "STRING", FieldPath: []string{"metadata", "name"}},
			{Name: "namespace", Type: "STRING", FieldPath: []string{"metadata", "namespace"}},
			{Name: "labels", Type: "MAP", FieldPath: []string{"metadata", "labels"}},
			{Name: "annotations", Type: "MAP", FieldPath: []string{"metadata", "annotations"}},
			{Name: "created_at", Type: "TIME", FieldPath: []string{"metadata", "creationTimestamp"}},
			{Name: "status", Type: "STRING", FieldPath: []string{"status", "phase"}},
			{Name: "node", Type: "STRING", FieldPath: []string{"spec", "nodeName"}},
			{Name: "pod_ip", Type: "STRING", FieldPath: []string{"status", "podIP"}},
		},
	}
}
