import {
  CircularProgress,
  CircularProgressIndicator,
  CircularProgressRange,
  CircularProgressTrack,
} from "@workspace/ui/components/circular-progress"
import type { Pod, PodQuestionSummary } from "@/lib/pods/pod-types"
import { Button } from "@workspace/ui/components/button"
import { CopyIcon } from "@hugeicons/core-free-icons"
import { GrainientBackground } from "@/components/app-shell/grainient-background"
import { HugeiconsIcon } from "@hugeicons/react"
import { PodCoverImage } from "@/components/pods/pod-cover-image"
import { PodCreators } from "@/components/pods/pod-creators"
import type { ReactNode } from "react"
import { RelativeTimeCard } from "@workspace/ui/components/relative-time-card"
import { Separator } from "@workspace/ui/components/separator"
import { cn } from "@workspace/ui/lib/utils"

function PodHeaderMetaChip({
  icon,
  value,
  label,
  className,
}: {
  icon?: ReactNode
  value: ReactNode
  label: string
  className?: string
}) {
  return (
    <div className={cn("flex items-center gap-2 text-sm", className)}>
      {icon}
      <span className="whitespace-nowrap">
        <span className="font-medium">{value}</span> {label}
      </span>
    </div>
  )
}

export function PodHeader({
  pod,
  questionSummary = null,
  showClone = true,
  onClone,
}: {
  pod: Pod
  questionSummary?: PodQuestionSummary | null
  showClone?: boolean
  onClone?: () => void
}) {
  return (
    <div className="relative overflow-hidden">
      <div className="pointer-events-none absolute inset-0 mb-1 overflow-hidden rounded-b-[40px] shadow ring-1 ring-border/50">
        <GrainientBackground className="opacity-40" />
      </div>
      <div className="relative z-10 mx-auto max-w-7xl px-4 py-12 lg:px-6">
        <div className="flex flex-col gap-8 md:flex-row md:items-start">
          <div className="mx-auto hidden shrink-0 md:mx-0 lg:block">
            <PodCoverImage
              src={pod.image}
              alt={pod.title}
              loading="eager"
              sizes="(min-width: 1280px) 224px, 192px"
              className="size-48 rounded-3xl shadow xl:h-56 xl:w-45"
            />
          </div>

          <div className="relative flex min-w-0 flex-1 flex-col md:min-h-56">
            {showClone && (
              <div className="mb-4 flex justify-end md:absolute md:top-0 md:right-0 md:mb-0">
                <Button
                  onClick={onClone}
                  disabled={!onClone || pod.templates_unavailable}
                >
                  <HugeiconsIcon icon={CopyIcon} data-icon="inline-start" />
                  Clone
                </Button>
              </div>
            )}

            <div className="flex flex-1 flex-col justify-center">
              <div
                className={cn("flex flex-col gap-2", showClone && "md:pr-24")}
              >
                <h1 className="font-heading text-4xl font-extrabold tracking-tight sm:text-5xl">
                  {pod.title}
                </h1>
                <p className="text-lg leading-relaxed text-muted-foreground">
                  {pod.description}
                </p>
                {pod.templates_unavailable && (
                  <p className="text-sm font-medium">
                    Cloning unavailable. A required template needs repair.
                  </p>
                )}
              </div>

              <div className="mt-6 flex flex-col gap-3">
                <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
                  <div className="flex min-w-0 flex-wrap items-center gap-2 text-sm text-muted-foreground">
                    <div className="flex flex-wrap items-center gap-2">
                      <span>Created</span>
                      <RelativeTimeCard
                        date={pod.created_at}
                        delay={50}
                        closeDelay={150}
                        className="text-foreground"
                      />
                    </div>
                    {pod.creators.length > 0 && (
                      <div className="flex min-w-0 items-center gap-2">
                        <span>by</span>
                        <PodCreators creators={pod.creators} />
                      </div>
                    )}
                  </div>

                  <div className="flex items-center gap-4">
                    <Separator
                      orientation="vertical"
                      className="bg-foreground/15"
                    />
                    <PodHeaderMetaChip
                      icon={
                        <HugeiconsIcon
                          icon={CopyIcon}
                          className="size-4 text-muted-foreground"
                        />
                      }
                      value={pod.clone_count}
                      label="Clones"
                    />
                    {questionSummary && questionSummary.total > 0 && (
                      <>
                        <Separator
                          orientation="vertical"
                          className="bg-foreground/15"
                        />
                        <PodHeaderMetaChip
                          icon={
                            <CircularProgress
                              size={16}
                              thickness={2}
                              value={questionSummary.progress}
                              aria-label="Questions answered"
                            >
                              <CircularProgressIndicator>
                                <CircularProgressTrack />
                                <CircularProgressRange />
                              </CircularProgressIndicator>
                            </CircularProgress>
                          }
                          value={`${questionSummary.answered} / ${questionSummary.total}`}
                          label="answered"
                        />
                      </>
                    )}
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
