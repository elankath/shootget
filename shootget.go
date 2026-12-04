package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/charmbracelet/log"
	gardenerauthv1alpha1 "github.com/gardener/gardener/pkg/apis/authentication/v1alpha1"
	gardenercorev1beta1 "github.com/gardener/gardener/pkg/apis/core/v1beta1"
	gardenerextensionsv1alpha1 "github.com/gardener/gardener/pkg/apis/extensions/v1alpha1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"
)

// CLI defines the structure for the shootget command.
type CLI struct {
	Landscape   string `name:"landscape" short:"l" help:"Gardener Landscape Name" placeholder:"<NAME>" required:""`
	Project     string `name:"project" short:"" help:"Project name or * for all" default:"*"`
	DownloadDir string `name:"download" short:"d" help:"Download Directory Path" type:"existingdir" placeholder:"<PATH>" required:""`
	Version     bool   `help:"Show version" short:"v"`
}

// AppContext defines the application context for the shootget program
type AppContext struct {
	context.Context
}

func main() {
	var (
		cli    CLI
		appCtx = AppContext{
			Context: context.Background(),
		}
	)
	ctx := kong.Parse(&cli,
		kong.Name("shootget"),
		kong.Description("CLI tool to download shoot YAML's for a specified gardener landscape"),
		kong.UsageOnError(),
		kong.ConfigureHelp(kong.HelpOptions{
			Compact: true,
		}),
		kong.Bind(appCtx),
	)
	if cli.Version {
		fmt.Println("shootget v0.1.0")
		return
	}
	err := ctx.Run()
	ctx.FatalIfErrorf(err) // nice error + exit
}

func (c *CLI) Run(ctx AppContext) error {
	var (
		scheme          = runtime.NewScheme()
		landscapeClient client.Client
		err             error
		//projects        []gardenercorev1beta1.Project
		shoots []gardenercorev1beta1.Shoot
	)
	if err = registerSchemes(scheme); err != nil {
		return err
	}
	log.Info("Creating client for:", "landscape", c.Landscape)
	if landscapeClient, err = createLandscapeClient(scheme, c.Landscape); err != nil {
		return err
	}
	//log.Info("Creating directory if not exists:", "downloadDir", c.DownloadDir)
	//if err = os.MkdirAll(c.DownloadDir, 0755); err != nil {
	//	return err
	//}
	//projects, err = getAllProjects(ctx, landscapeClient)
	//for _, p := range projects {
	//	log.Info("Getting shoots for project:", "projectName", p.Name)
	//}
	log.Info("Getting all shoots in:", "landscape", c.Landscape)
	shoots, err = getAllShoots(ctx, landscapeClient, "")
	for _, s := range shoots {
		shootFileName := fmt.Sprintf("%s--%s.yaml", s.Namespace, s.Name)
		s.ManagedFields = nil // clear managed fields
		delete(s.ObjectMeta.Annotations, "kubectl.kubernetes.io/last-applied-configuration")
		if err = WriteObjectToYAML(&s, c.DownloadDir, shootFileName); err != nil {
			return err
		}
		log.Info("Downloaded shoot yaml:", "shootName", s.Name, "shootFileName", shootFileName, "downloadDir", c.DownloadDir)
	}
	log.Info("total shoots", "numShoots", len(shoots))
	return nil
}

func WriteObjectToYAML(obj any, dir, filename string) error {
	data, err := yaml.Marshal(obj)
	if err != nil {
		return err
	}
	p := filepath.Join(dir, filename)
	return os.WriteFile(p, data, 0644)
}

func getAllProjects(ctx context.Context, landscapeClient client.Client) (projects []gardenercorev1beta1.Project, err error) {
	var projectList gardenercorev1beta1.ProjectList
	if err = landscapeClient.List(ctx, &projectList, &client.ListOptions{}); err != nil {
		return
	}
	projects = projectList.Items
	return
}

func getAllShoots(ctx context.Context, landscapeClient client.Client, projectName string) (shoots []gardenercorev1beta1.Shoot, err error) {
	var shootList gardenercorev1beta1.ShootList
	if err = landscapeClient.List(ctx, &shootList, &client.ListOptions{}); err != nil {
		return
	}
	shoots = shootList.Items
	return
}

func targetGardenLandscape(landscape string) error {
	var scheme = runtime.NewScheme()
	err := registerSchemes(scheme)
	if err != nil {
		return err
	}
	if err := os.Setenv("GCTL_SESSION_ID", "shootget"); err != nil {
		return err
	}
	cmdArgs := fmt.Sprintf("target --garden %s", landscape)
	cmd := exec.Command("gardenctl", strings.Split(cmdArgs, " ")...)
	var capturedOut, capturedErr strings.Builder
	cmd.Stdout = &capturedOut
	cmd.Stderr = &capturedErr
	err = cmd.Run()
	if err != nil {
		log.Error("error running gardenctl", "cmd", cmdArgs, "error", err)
		return err
	}
	log.Info("successfully ran gardenctl", "cmd", "output", capturedOut.String())
	return nil
}

func registerSchemes(clientScheme *runtime.Scheme) error {
	if err := clientgoscheme.AddToScheme(clientScheme); err != nil {
		return fmt.Errorf("failed to add kubernetes scheme: %w", err)
	}
	if err := gardenercorev1beta1.AddToScheme(clientScheme); err != nil {
		return fmt.Errorf("failed to add gardener core scheme: %w", err)
	}
	if err := gardenerauthv1alpha1.AddToScheme(clientScheme); err != nil {
		return fmt.Errorf("failed to add gardener auth scheme: %w", err)
	}
	if err := gardenerextensionsv1alpha1.AddToScheme(clientScheme); err != nil {
		return fmt.Errorf("failed to add gardener extensions scheme: %w", err)
	}
	return nil
}

func createLandscapeClient(scheme *runtime.Scheme, landscape string) (client.Client, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	landscapeKubeconfigPath := path.Join(homeDir, ".garden", "landscapes", landscape, "oidc-kubeconfig.yaml")
	_, err = os.Stat(landscapeKubeconfigPath)
	if err != nil {
		return nil, err
	}

	restCfg, err := clientcmd.BuildConfigFromFlags("", landscapeKubeconfigPath)
	if err != nil {
		return nil, fmt.Errorf("failed to create rest.Config from kubeconfig %q: %w", landscapeKubeconfigPath, err)
	}

	return client.New(restCfg, client.Options{Scheme: scheme})
}
