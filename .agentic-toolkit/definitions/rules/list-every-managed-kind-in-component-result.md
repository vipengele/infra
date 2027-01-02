---
description: A component lists every kind it manages in Result.Kinds, including kinds it renders no object of.
---
# List every kind a component manages in its Result.Kinds

The engine looks for objects to remove only through the kinds in `Result.Kinds`. A kind left out, or
listed only when an object of it is rendered, keeps its objects in the cluster after the manifest drops
them.

## Applies to

Every `kube.Component` under `source/infra/internal/`, such as `namespaces.Render`.

## Example

```go
result := kube.Result{Kinds: []schema.GroupVersionKind{namespaceKind}} // RIGHT: set before any condition
if !validate.IsCloud(in.Set) {
	return result, nil
}
```
