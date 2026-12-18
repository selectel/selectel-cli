package craas

import (
	"sort"
	"strings"
	"time"

	"github.com/selectel/craas-go/pkg/v1/repository"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/spf13/cobra"
)

func newImageCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "image",
		Aliases: []string{"images"},
		Short:   "Manage images of a repository",
	}
	cmd.AddCommand(
		newImageListCommand(f),
		newImageTagsCommand(f),
		newImageLayersCommand(f),
		newImageDeleteCommand(f),
	)

	return cmd
}

func newImageListCommand(f *cmdutil.Factory) *cobra.Command {
	var registryID, repo string
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List images of a repository, newest first",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := newClient(cmd.Context(), f)
			if err != nil {
				return err
			}
			images, rr, err := repository.ListImages(cmd.Context(), c, registryID, repo)
			if err != nil {
				return apiErr(rr, err)
			}
			if images == nil {
				images = []*repository.Image{}
			}
			sort.SliceStable(images, func(i, j int) bool { return images[i].CreatedAt.After(images[j].CreatedAt) })
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(images, func() *output.Table {
				t := &output.Table{Headers: []string{"DIGEST", "TAGS", "SIZE", "CREATED"}}
				for _, im := range images {
					tags := strings.Join(im.Tags, ",")
					if tags == "" {
						tags = "<untagged>"
					}
					t.AddRow(im.Digest, tags, humanBytes(im.Size), im.CreatedAt.Format(time.RFC3339))
				}

				return t
			})
		},
	}
	registryFlag(cmd, &registryID)
	repositoryFlag(cmd, &repo)

	return cmd
}

func newImageTagsCommand(f *cmdutil.Factory) *cobra.Command {
	var registryID, repo string
	cmd := &cobra.Command{
		Use:   "tags",
		Short: "List tags of a repository",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := newClient(cmd.Context(), f)
			if err != nil {
				return err
			}
			tags, rr, err := repository.ListTags(cmd.Context(), c, registryID, repo)
			if err != nil {
				return apiErr(rr, err)
			}
			if tags == nil {
				tags = []string{}
			}
			sort.Strings(tags)
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(tags, func() *output.Table {
				t := &output.Table{Headers: []string{"TAG"}}
				for _, tag := range tags {
					t.AddRow(tag)
				}

				return t
			})
		},
	}
	registryFlag(cmd, &registryID)
	repositoryFlag(cmd, &repo)

	return cmd
}

func newImageLayersCommand(f *cmdutil.Factory) *cobra.Command {
	var registryID, repo string
	cmd := &cobra.Command{
		Use:   "layers <digest-or-tag>",
		Short: "List layers of an image",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClient(cmd.Context(), f)
			if err != nil {
				return err
			}
			layers, rr, err := repository.ListImageLayers(cmd.Context(), c, registryID, repo, args[0])
			if err != nil {
				return apiErr(rr, err)
			}
			if layers == nil {
				layers = []*repository.Layer{}
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(layers, func() *output.Table {
				t := &output.Table{Headers: []string{"DIGEST", "SIZE"}}
				for _, l := range layers {
					t.AddRow(l.Digest, humanBytes(l.Size))
				}

				return t
			})
		},
	}
	registryFlag(cmd, &registryID)
	repositoryFlag(cmd, &repo)

	return cmd
}

func newImageDeleteCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		registryID, repo string
		yes              bool
	)
	cmd := &cobra.Command{
		Use:     "delete <digest-or-tag>",
		Aliases: []string{"rm"},
		Short:   "Delete an image manifest with all its tags",
		Long: `Delete an image manifest. Deleting by tag removes the whole manifest,
including the other tags that point to it. The space is released by
garbage collection: 'selectel craas gc start'.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f)
			if err != nil {
				return err
			}
			if err := f.Confirm(yes, "Delete image %s from repository %q?", args[0], repo); err != nil {
				return err
			}
			if rr, err := repository.DeleteImageManifest(ctx, c, registryID, repo, args[0]); err != nil {
				return apiErr(rr, err)
			}
			f.Progressf("Image %s deleted", args[0])

			return nil
		},
	}
	registryFlag(cmd, &registryID)
	repositoryFlag(cmd, &repo)
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")

	return cmd
}
