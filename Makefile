ENVTEST_K8S_VERSION ?= 1.37.x

.PHONY: generate build vet test filter-test chart-crd chart-check e2e

# DeepCopy, CRDs and the two Roles. Rerun after changing api/ or a +kubebuilder:rbac marker.
generate:
	go tool controller-gen object:headerFile=hack/boilerplate.go.txt paths=./api/v1alpha1
	go tool controller-gen crd paths=./api/v1alpha1 output:crd:artifacts:config=config/crd
	go tool controller-gen rbac:roleName=kube-agent-workspaces paths=./internal/controller output:rbac:artifacts:config=config/rbac
	go tool controller-gen rbac:roleName=kube-agent-workspaces-gateway paths=./internal/gateway output:rbac:artifacts:config=config/rbac/gateway

build:
	go build ./...

vet:
	go vet ./...

# envtest needs kube-apiserver and etcd binaries; setup-envtest fetches them. controller-runtime's
# envtest does not build on Windows: run this target in a golang container there.
test:
	KUBEBUILDER_ASSETS="$$(go tool setup-envtest use $(ENVTEST_K8S_VERSION) -p path)" go test ./...

# The filter in front of LiteLLM, without LiteLLM.
filter-test:
	python3 test/litellm/filter_test.py

# The chart ships copies of the generated CRDs (Helm installs crds/ before templates).
chart-crd:
	cp config/crd/*.yaml charts/kube-agent-workspaces/crds/

# The test that compares the chart's Role with the generated one is part of `make test`.
chart-check:
	helm lint charts/kube-agent-workspaces --strict

# Needs docker, kind and go.
e2e:
	bash hack/e2e.sh
