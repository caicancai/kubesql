package catalog

// BuiltinPods returns the default Kubernetes Pod table. It mirrors:
//
//	CREATE TABLE pods (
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
	return builtinPods("pods")
}

func builtinPods(name string) TableSpec {
	return TableSpec{
		Name:            name,
		Resource:        "pods",
		APIVersion:      "v1",
		NamespaceScoped: true,
		Pushdown: PushdownSpec{
			NamespaceColumn: "namespace",
			FieldSelectors: map[string]string{
				"name":   "metadata.name",
				"status": "status.phase",
				"node":   "spec.nodeName",
			},
			LabelSelector: []string{"labels"},
		},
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

func BuiltinDeployments() TableSpec {
	return TableSpec{
		Name:            "deployments",
		Resource:        "deployments",
		APIVersion:      "apps/v1",
		NamespaceScoped: true,
		Columns: []ColumnSpec{
			{Name: "name", Type: "STRING", FieldPath: []string{"metadata", "name"}},
			{Name: "namespace", Type: "STRING", FieldPath: []string{"metadata", "namespace"}},
			{Name: "replicas", Type: "INT", FieldPath: []string{"spec", "replicas"}},
			{Name: "ready", Type: "INT", FieldPath: []string{"status", "readyReplicas"}},
			{Name: "available", Type: "INT", FieldPath: []string{"status", "availableReplicas"}},
			{Name: "updated", Type: "INT", FieldPath: []string{"status", "updatedReplicas"}},
			{Name: "images", Type: "STRING", FieldPath: []string{"spec", "template", "spec", "containers", "images"}},
			{Name: "created_at", Type: "TIME", FieldPath: []string{"metadata", "creationTimestamp"}},
		},
	}
}

func BuiltinServices() TableSpec {
	return TableSpec{
		Name:            "services",
		Resource:        "services",
		APIVersion:      "v1",
		NamespaceScoped: true,
		Columns: []ColumnSpec{
			{Name: "name", Type: "STRING", FieldPath: []string{"metadata", "name"}},
			{Name: "namespace", Type: "STRING", FieldPath: []string{"metadata", "namespace"}},
			{Name: "type", Type: "STRING", FieldPath: []string{"spec", "type"}},
			{Name: "cluster_ip", Type: "STRING", FieldPath: []string{"spec", "clusterIP"}},
			{Name: "ports", Type: "STRING", FieldPath: []string{"spec", "ports"}},
			{Name: "selector", Type: "MAP", FieldPath: []string{"spec", "selector"}},
			{Name: "created_at", Type: "TIME", FieldPath: []string{"metadata", "creationTimestamp"}},
		},
	}
}

func BuiltinNodes() TableSpec {
	return TableSpec{
		Name:            "nodes",
		Resource:        "nodes",
		APIVersion:      "v1",
		NamespaceScoped: false,
		Columns: []ColumnSpec{
			{Name: "name", Type: "STRING", FieldPath: []string{"metadata", "name"}},
			{Name: "status", Type: "STRING", FieldPath: []string{"status", "ready"}},
			{Name: "internal_ip", Type: "STRING", FieldPath: []string{"status", "addresses", "internalIP"}},
			{Name: "kubelet_version", Type: "STRING", FieldPath: []string{"status", "nodeInfo", "kubeletVersion"}},
			{Name: "os_image", Type: "STRING", FieldPath: []string{"status", "nodeInfo", "osImage"}},
			{Name: "created_at", Type: "TIME", FieldPath: []string{"metadata", "creationTimestamp"}},
		},
	}
}

func BuiltinEvents() TableSpec {
	return TableSpec{
		Name:            "events",
		Resource:        "events",
		APIVersion:      "v1",
		NamespaceScoped: true,
		Columns: []ColumnSpec{
			{Name: "name", Type: "STRING", FieldPath: []string{"metadata", "name"}},
			{Name: "namespace", Type: "STRING", FieldPath: []string{"metadata", "namespace"}},
			{Name: "reason", Type: "STRING", FieldPath: []string{"reason"}},
			{Name: "type", Type: "STRING", FieldPath: []string{"type"}},
			{Name: "regarding", Type: "STRING", FieldPath: []string{"involvedObject", "name"}},
			{Name: "message", Type: "STRING", FieldPath: []string{"message"}},
			{Name: "created_at", Type: "TIME", FieldPath: []string{"lastTimestamp"}},
		},
	}
}
