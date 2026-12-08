import Image from "next/image";

export function BrandMark({ className }: { className?: string }) {
  return (
    <Image
      src="/icon.svg"
      alt=""
      width={36}
      height={36}
      className={className}
      unoptimized
    />
  );
}
