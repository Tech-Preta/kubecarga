// Command kubecarga creates deployments in a loop to put load on a Kubernetes
// cluster. Everything a run creates carries its run id as a label, so the run
// can be cleaned up without touching anyone else's workloads.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	managedByLabel = "app.kubernetes.io/managed-by"
	managedByValue = "kubecarga"
	runLabel       = "kubecarga.io/run"
	createTimeout  = 15 * time.Second
)

type options struct {
	kubeconfig string
	namespace  string
	image      string
	replicas   int
	interval   time.Duration
	count      int
	duration   time.Duration
	prefix     string
	qps        float64
	burst      int
	cleanup    bool
	dryRun     bool
}

type stats struct {
	created int
	failed  int
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	if err := realMain(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func realMain() error {
	o := parseFlags()
	if err := o.validate(); err != nil {
		return err
	}

	client, err := newClient(o)
	if err != nil {
		return err
	}

	runID := fmt.Sprintf("%s-%d", time.Now().Format("20060102-150405"), os.Getpid())

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Printf("run %s: namespace=%s image=%s replicas=%d interval=%s qps=%.0f burst=%d",
		runID, o.namespace, o.image, o.replicas, o.interval, o.qps, o.burst)

	if o.cleanup && !o.dryRun {
		defer func() {
			if err := cleanup(client, o, runID); err != nil {
				log.Printf("cleanup of run %s: %v", runID, err)
				return
			}
			log.Printf("cleanup of run %s: done", runID)
		}()
	}

	st := run(ctx, client, o, runID)
	log.Printf("stopped: %d created, %d failed", st.created, st.failed)
	if st.failed > 0 {
		return fmt.Errorf("%d of %d creations failed", st.failed, st.created+st.failed)
	}
	return nil
}

func parseFlags() options {
	var o options
	flag.StringVar(&o.kubeconfig, "kubeconfig", "", "kubeconfig path (default: $KUBECONFIG, else in-cluster)")
	flag.StringVar(&o.namespace, "namespace", "default", "namespace for the deployments")
	flag.StringVar(&o.image, "image", "nginx", "container image")
	flag.IntVar(&o.replicas, "replicas", 1, "replicas per deployment")
	flag.DurationVar(&o.interval, "interval", 5*time.Second, "time between two deployments")
	flag.IntVar(&o.count, "count", 0, "number of deployments (0: until stopped)")
	flag.DurationVar(&o.duration, "duration", 0, "how long to run (0: until stopped)")
	flag.StringVar(&o.prefix, "prefix", "kubecarga", "deployment name prefix")
	flag.Float64Var(&o.qps, "qps", 20, "client-go requests per second")
	flag.IntVar(&o.burst, "burst", 40, "client-go burst")
	flag.BoolVar(&o.cleanup, "cleanup", true, "delete this run's deployments on exit")
	flag.BoolVar(&o.dryRun, "dry-run", false, "let the API server validate without creating")
	flag.Parse()
	return o
}

func (o options) validate() error {
	switch {
	case o.namespace == "":
		return errors.New("-namespace is required")
	case o.prefix == "":
		return errors.New("-prefix is required")
	case o.replicas < 1:
		return errors.New("-replicas must be at least 1")
	case o.interval <= 0:
		return errors.New("-interval must be greater than 0")
	case o.count < 0:
		return errors.New("-count cannot be negative")
	case o.duration < 0:
		return errors.New("-duration cannot be negative")
	case o.qps <= 0:
		return errors.New("-qps must be greater than 0")
	case o.burst < 1:
		return errors.New("-burst must be at least 1")
	}
	return nil
}

func newClient(o options) (kubernetes.Interface, error) {
	cfg, err := newConfig(o.kubeconfig)
	if err != nil {
		return nil, err
	}
	// client-go defaults to 5 requests per second and a burst of 10, which caps
	// the load long before the cluster feels it.
	cfg.QPS = float32(o.qps)
	cfg.Burst = o.burst
	return kubernetes.NewForConfig(cfg)
}

func newConfig(kubeconfig string) (*rest.Config, error) {
	if kubeconfig == "" {
		kubeconfig = os.Getenv("KUBECONFIG")
	}
	if kubeconfig == "" {
		return rest.InClusterConfig()
	}
	return clientcmd.BuildConfigFromFlags("", kubeconfig)
}

// run creates deployments until the count, the duration or the context ends.
func run(ctx context.Context, client kubernetes.Interface, o options, runID string) stats {
	var st stats
	start := time.Now()
	ticker := time.NewTicker(o.interval)
	defer ticker.Stop()

loop:
	for seq := 0; ; seq++ {
		if ctx.Err() != nil {
			break
		}
		if o.count > 0 && seq >= o.count {
			break
		}
		if o.duration > 0 && time.Since(start) >= o.duration {
			break
		}

		name := fmt.Sprintf("%s-%s-%05d", o.prefix, runID, seq)
		switch err := create(ctx, client, o, name, runID); {
		case err == nil:
			st.created++
			log.Printf("created %s/%s", o.namespace, name)
		case ctx.Err() != nil:
			break loop
		default:
			st.failed++
			log.Printf("create %s/%s: %v", o.namespace, name, err)
		}

		select {
		case <-ctx.Done():
			break loop
		case <-ticker.C:
		}
	}
	return st
}

func create(ctx context.Context, client kubernetes.Interface, o options, name, runID string) error {
	ctx, cancel := context.WithTimeout(ctx, createTimeout)
	defer cancel()

	opts := metav1.CreateOptions{}
	if o.dryRun {
		opts.DryRun = []string{metav1.DryRunAll}
	}
	_, err := client.AppsV1().Deployments(o.namespace).Create(ctx, newDeployment(o, name, runID), opts)
	return err
}

func newDeployment(o options, name, runID string) *appsv1.Deployment {
	labels := map[string]string{
		"app":          managedByValue,
		managedByLabel: managedByValue,
		runLabel:       runID,
	}
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:   name,
			Labels: labels,
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: i32(o.replicas),
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"app":    managedByValue,
					runLabel: runID,
				},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{Name: "app", Image: o.image},
					},
				},
			},
		},
	}
}

// cleanup deletes only the deployments of one run, by its label.
func cleanup(client kubernetes.Interface, o options, runID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	selector := runLabel + "=" + runID
	list, err := client.AppsV1().Deployments(o.namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return err
	}
	for _, d := range list.Items {
		if err := client.AppsV1().Deployments(o.namespace).Delete(ctx, d.Name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("delete %s: %w", d.Name, err)
		}
	}
	return nil
}

func i32(i int) *int32 {
	v := int32(i)
	return &v
}
