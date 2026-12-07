package main

import (
	"context"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func testOptions(count int) options {
	return options{
		namespace: "default",
		image:     "nginx",
		replicas:  1,
		interval:  time.Millisecond,
		count:     count,
		prefix:    "kubecarga",
	}
}

func list(t *testing.T, client *fake.Clientset) int {
	t.Helper()
	got, err := client.AppsV1().Deployments("default").List(context.Background(), metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	return len(got.Items)
}

func TestRunCreatesUniqueLabelledDeployments(t *testing.T) {
	client := fake.NewSimpleClientset()
	o := testOptions(3)

	st := run(context.Background(), client, o, "run-a")
	if st.created != 3 || st.failed != 0 {
		t.Fatalf("stats = %+v, want 3 created and 0 failed", st)
	}

	got, err := client.AppsV1().Deployments("default").List(context.Background(), metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got.Items) != 3 {
		t.Fatalf("got %d deployments, want 3", len(got.Items))
	}

	names := map[string]bool{}
	for _, d := range got.Items {
		if names[d.Name] {
			t.Errorf("duplicate name %q", d.Name)
		}
		names[d.Name] = true

		if d.Labels[runLabel] != "run-a" || d.Labels[managedByLabel] != managedByValue {
			t.Errorf("%s: labels = %v", d.Name, d.Labels)
		}
		if d.Spec.Selector.MatchLabels[runLabel] != "run-a" {
			t.Errorf("%s: selector = %v", d.Name, d.Spec.Selector.MatchLabels)
		}
		if d.Spec.Template.Labels[runLabel] != "run-a" {
			t.Errorf("%s: pod labels = %v", d.Name, d.Spec.Template.Labels)
		}
	}
}

func TestCleanupKeepsOtherRuns(t *testing.T) {
	client := fake.NewSimpleClientset()
	o := testOptions(2)

	run(context.Background(), client, o, "mine")
	if _, err := client.AppsV1().Deployments("default").Create(
		context.Background(), newDeployment(o, "other-00000", "theirs"), metav1.CreateOptions{},
	); err != nil {
		t.Fatalf("seed other run: %v", err)
	}

	if err := cleanup(client, o, "mine"); err != nil {
		t.Fatalf("cleanup: %v", err)
	}

	got, err := client.AppsV1().Deployments("default").List(context.Background(), metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Name != "other-00000" {
		t.Fatalf("left %d deployments, want only other-00000", len(got.Items))
	}
}

func TestRunStopsAtCount(t *testing.T) {
	client := fake.NewSimpleClientset()
	o := testOptions(2)

	run(context.Background(), client, o, "run-b")
	if n := list(t, client); n != 2 {
		t.Fatalf("got %d deployments, want 2", n)
	}
}

func TestRunStopsWhenContextIsCancelled(t *testing.T) {
	client := fake.NewSimpleClientset()
	o := testOptions(0)
	o.interval = time.Hour

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if st := run(ctx, client, o, "run-c"); st.created != 0 {
		t.Fatalf("created %d deployments after cancellation, want 0", st.created)
	}
}
